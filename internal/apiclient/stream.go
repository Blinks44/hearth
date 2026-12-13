package apiclient

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// WSClient manages one active WebSocket connection off the UI thread.
type WSClient struct {
	mu     sync.Mutex
	conn   *websocket.Conn
	closed bool
}

// ConnectWebSocket opens a WebSocket connection using github.com/gorilla/websocket
// and delivers incoming frames via onMessage until ctx is canceled or Close is called.
func ConnectWebSocket(
	ctx context.Context,
	req Request,
	opts RunOptions,
	onMessage func(StreamMessage),
	onClose func(error),
) (*WSClient, error) {
	resolve := func(s string) string { return ResolveTemplate(s, opts.Vars) }
	rawURL := strings.TrimSpace(resolve(BuildURLWithParams(req.URL, req.Params)))
	if rawURL == "" {
		return nil, errors.New("WebSocket URL is empty")
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("invalid WebSocket URL: %w", err)
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http":
		parsed.Scheme = "ws"
	case "https":
		parsed.Scheme = "wss"
	case "ws", "wss":
	default:
		parsed.Scheme = "ws"
	}

	tlsCfg, err := buildTLSConfig(strings.TrimSpace(resolve(req.CustomCAPath)), opts.ExtraCAPEM)
	if err != nil {
		return nil, err
	}
	proxyFunc := http.ProxyFromEnvironment
	if rawProxy := strings.TrimSpace(resolve(req.ProxyURL)); rawProxy != "" {
		pu, err := url.Parse(rawProxy)
		if err != nil {
			return nil, fmt.Errorf("invalid proxy URL: %w", err)
		}
		proxyFunc = http.ProxyURL(pu)
	}

	headers := http.Header{}
	for _, h := range req.Headers {
		if !h.Enabled || strings.TrimSpace(h.Key) == "" {
			continue
		}
		headers.Add(strings.TrimSpace(resolve(h.Key)), strings.TrimSpace(resolve(h.Value)))
	}
	if req.Auth.Type == AuthBearer && headers.Get("Authorization") == "" {
		if tok := strings.TrimSpace(resolve(req.Auth.Token)); tok != "" {
			headers.Set("Authorization", "Bearer "+tok)
		}
	}

	dialer := &websocket.Dialer{
		Proxy:            proxyFunc,
		HandshakeTimeout: 15 * time.Second,
		TLSClientConfig:  tlsCfg,
	}

	conn, _, err := dialer.DialContext(ctx, parsed.String(), headers)
	if err != nil {
		return nil, fmt.Errorf("WebSocket dial failed: %w", err)
	}

	client := &WSClient{conn: conn}

	go func() {
		<-ctx.Done()
		_ = client.Close()
	}()

	go func() {
		var closeErr error
		defer func() {
			_ = client.Close()
			if onClose != nil {
				onClose(closeErr)
			}
		}()
		for {
			msgType, payload, err := conn.ReadMessage()
			if err != nil {
				if !client.isClosed() && ctx.Err() == nil {
					closeErr = err
				}
				return
			}
			if onMessage != nil {
				onMessage(StreamMessage{
					Timestamp: time.Now(),
					Direction: "in",
					Data:      string(payload),
					Binary:    msgType == websocket.BinaryMessage,
				})
			}
		}
	}()

	return client, nil
}

// Send writes a text frame to the open WebSocket connection.
func (c *WSClient) Send(text string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.conn == nil {
		return errors.New("WebSocket is closed")
	}
	if err := c.conn.WriteMessage(websocket.TextMessage, []byte(text)); err != nil {
		return fmt.Errorf("WebSocket send: %w", err)
	}
	return nil
}

// Close closes the WebSocket connection cleanly.
func (c *WSClient) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	conn := c.conn
	c.mu.Unlock()
	if conn != nil {
		_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
		return conn.Close()
	}
	return nil
}

func (c *WSClient) isClosed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

// StreamSSE connects to a Server-Sent Events endpoint and delivers parsed
// events via onMessage until ctx is canceled or EOF is reached.
func StreamSSE(
	ctx context.Context,
	req Request,
	opts RunOptions,
	onMessage func(StreamMessage),
) error {
	httpReq, err := buildHTTPRequest(ctx, req, opts.Vars)
	if err != nil {
		return err
	}
	if httpReq.Header.Get("Accept") == "" {
		httpReq.Header.Set("Accept", "text/event-stream")
	}
	httpReq.Header.Set("Cache-Control", "no-cache")

	transport, err := buildTransport(req, opts.Vars, opts.ExtraCAPEM)
	if err != nil {
		return err
	}
	defer transport.CloseIdleConnections()

	client := &http.Client{Transport: transport}
	resp, err := client.Do(httpReq)
	if err != nil {
		return fmt.Errorf("SSE connect failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 400 {
		return fmt.Errorf("SSE endpoint returned %s", resp.Status)
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	var eventName, eventID string
	var dataLines []string

	emit := func() {
		if len(dataLines) == 0 && eventName == "" {
			return
		}
		if onMessage != nil {
			onMessage(StreamMessage{
				Timestamp: time.Now(),
				Direction: "in",
				Event:     eventName,
				ID:        eventID,
				Data:      strings.Join(dataLines, "\n"),
			})
		}
		eventName = ""
		eventID = ""
		dataLines = nil
	}

	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			emit()
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue // SSE comment / keep-alive
		}
		field, val, hasColon := strings.Cut(line, ":")
		if hasColon && strings.HasPrefix(val, " ") {
			val = val[1:]
		}
		switch field {
		case "event":
			eventName = val
		case "id":
			eventID = val
		case "data":
			dataLines = append(dataLines, val)
		}
	}
	emit()
	if err := scanner.Err(); err != nil && ctx.Err() == nil {
		return fmt.Errorf("SSE read error: %w", err)
	}
	return nil
}
