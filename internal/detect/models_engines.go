package detect

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Blinks44/hearth/internal/inventory"
	"github.com/Blinks44/hearth/internal/run"
	"github.com/Blinks44/hearth/internal/sysenv"
)

var (
	tableColSplit  = regexp.MustCompile(`\t|\s{2,}`)
	llamaBuildRe   = regexp.MustCompile(`version:\s*([^\s(]+)`)
	sizeTokenRe    = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?)\s*([KMGT]?i?B)$`)
	dockerModelsTO = 2 * time.Second
)

type ollamaPSEntry struct {
	VRAM      int64
	Processor string
	Context   int
	Until     string
}

// ollamaPS parses `ollama ps` tabular output across both older (no CONTEXT
// column) and newer Ollama releases.
func ollamaPS(out string) map[string]ollamaPSEntry {
	lines := strings.Split(out, "\n")
	if len(lines) < 2 {
		return nil
	}
	headers := splitCols(lines[0])
	colIdx := map[string]int{}
	for i, h := range headers {
		colIdx[strings.ToUpper(strings.TrimSpace(h))] = i
	}
	nameCol, ok := colIdx["NAME"]
	if !ok {
		return nil
	}
	res := map[string]ollamaPSEntry{}
	for _, line := range lines[1:] {
		if strings.TrimSpace(line) == "" {
			continue
		}
		cols := splitCols(line)
		if nameCol >= len(cols) || cols[nameCol] == "" {
			continue
		}
		var entry ollamaPSEntry
		if i, ok := colIdx["SIZE"]; ok && i < len(cols) {
			entry.VRAM = parseHumanBytes(cols[i])
		}
		if i, ok := colIdx["PROCESSOR"]; ok && i < len(cols) {
			entry.Processor = cols[i]
		}
		if i, ok := colIdx["CONTEXT"]; ok && i < len(cols) {
			if n, err := strconv.Atoi(strings.ReplaceAll(cols[i], ",", "")); err == nil && n > 0 {
				entry.Context = n
			}
		}
		if i, ok := colIdx["UNTIL"]; ok && i < len(cols) {
			entry.Until = cols[i]
		}
		res[cols[nameCol]] = entry
	}
	return res
}

func splitCols(line string) []string {
	parts := tableColSplit.Split(strings.TrimSpace(line), -1)
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func parseHumanBytes(s string) int64 {
	m := sizeTokenRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0
	}
	n, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0
	}
	switch m[2] {
	case "B":
		return int64(n)
	case "KB":
		return int64(n * 1e3)
	case "KiB":
		return int64(n * 1024)
	case "MB":
		return int64(n * 1e6)
	case "MiB":
		return int64(n * (1 << 20))
	case "GB":
		return int64(n * 1e9)
	case "GiB":
		return int64(n * (1 << 30))
	case "TB":
		return int64(n * 1e12)
	case "TiB":
		return int64(n * (1 << 40))
	}
	return 0
}

// OllamaModelInfo holds structured metadata parsed from `ollama show <name>`.
type OllamaModelInfo struct {
	Family       string
	Parameters   string
	Context      int
	Quant        string
	Capabilities []string
	License      string
}

// InspectOllamaModel runs `ollama show <name>` read-only on demand to retrieve
// detailed model metadata (architecture, parameters, context length,
// quantization, capabilities).
func InspectOllamaModel(ctx context.Context, r run.Runner, term sysenv.Env, ollamaPath, name string) (OllamaModelInfo, error) {
	if ollamaPath == "" {
		ollamaPath = exeName("ollama")
	}
	res, err := r.Run(ctx, run.Cmd{Args: []string{ollamaPath, "show", name}, Env: term, Timeout: 8 * time.Second})
	if err != nil {
		return OllamaModelInfo{}, fmt.Errorf("ollama show %s: %w", name, err)
	}
	if res.ExitCode != 0 {
		msg := strings.TrimSpace(string(res.Stderr))
		if msg == "" {
			msg = fmt.Sprintf("exit status %d", res.ExitCode)
		}
		return OllamaModelInfo{}, fmt.Errorf("ollama show %s: %s", name, msg)
	}
	return parseOllamaShow(string(res.Stdout)), nil
}

func parseOllamaShow(out string) OllamaModelInfo {
	var info OllamaModelInfo
	section := ""
	for line := range strings.SplitSeq(out, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		// Section headers in `ollama show` have 2 leading spaces (or 0); items have 4+.
		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		if indent <= 2 {
			section = strings.ToLower(trimmed)
			continue
		}
		switch section {
		case "model":
			cols := splitCols(trimmed)
			if len(cols) < 2 {
				continue
			}
			key, val := strings.ToLower(cols[0]), cols[1]
			switch key {
			case "architecture":
				info.Family = val
			case "parameters":
				info.Parameters = val
			case "context length":
				if n, err := strconv.Atoi(strings.ReplaceAll(val, ",", "")); err == nil && n > 0 {
					info.Context = n
				}
			case "quantization":
				info.Quant = val
			}
		case "capabilities":
			info.Capabilities = append(info.Capabilities, trimmed)
		case "license":
			if info.License == "" {
				info.License = trimmed
			}
		}
	}
	return info
}

// llamaCpp finds llama.cpp (llama-server / llama-cli) and cached GGUF models.
func llamaCpp(ctx context.Context, r run.Runner, term, gui sysenv.Env, home string) *inventory.ModelApp {
	f := newFinder("llama-server", term)
	f.lookPath(exeName("llama-server"), term, gui)
	if len(f.ins) == 0 {
		f.lookPath(exeName("llama-cli"), term, gui)
	}
	app := &inventory.ModelApp{Port: "8080"}
	if i := inventory.TerminalCopy(f.ins); i >= 0 {
		in := f.ins[i]
		app.Path, app.Source = in.Path, in.Source
		if res, err := r.Run(ctx, run.Cmd{Args: []string{in.Path, "--version"}, Env: term, Timeout: 3 * time.Second}); err == nil {
			if m := llamaBuildRe.FindSubmatch(append(res.Stdout, res.Stderr...)); m != nil {
				app.Version = string(m[1])
			}
		}
	}
	if dir := term.Get("LLAMA_CACHE"); dir != "" {
		app.Dir, app.DirVar = dir, "LLAMA_CACHE"
	} else if home != "" {
		candidates := []string{
			filepath.Join(home, "Library", "Caches", "llama.cpp"),
			filepath.Join(home, ".cache", "llama.cpp"),
		}
		if localAppData := term.Get("LOCALAPPDATA"); localAppData != "" {
			candidates = append(candidates, filepath.Join(localAppData, "llama.cpp"))
		}
		for _, c := range candidates {
			if exists(c) {
				app.Dir = c
				break
			}
		}
	}
	if app.Path == "" && app.Dir == "" {
		return nil
	}
	if app.Dir != "" {
		app.Models = scanGGUFDir(app.Dir)
	}
	return app
}

func scanGGUFDir(root string) []inventory.Model {
	var models []inventory.Model
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != root {
				if rel, rerr := filepath.Rel(root, path); rerr == nil && strings.Count(filepath.ToSlash(rel), "/") >= 2 {
					return fs.SkipDir
				}
			}
			return nil
		}
		if !strings.EqualFold(filepath.Ext(d.Name()), ".gguf") || strings.HasPrefix(strings.ToLower(d.Name()), "mmproj") {
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil || info.Size() == 0 {
			return nil
		}
		m := inventory.Model{
			Name:       strings.TrimSuffix(d.Name(), filepath.Ext(d.Name())),
			Format:     "GGUF",
			Path:       path,
			Size:       info.Size(),
			Frees:      info.Size(),
			Downloaded: info.ModTime(),
		}
		if q := ggufQuant.FindStringSubmatch(d.Name()); q != nil {
			m.Quant = strings.ToUpper(q[1])
		}
		models = append(models, m)
		return nil
	})
	return models
}

// mlx finds mlx-lm CLI tools and locally cached MLX models under Hugging Face hub.
func mlx(term, gui sysenv.Env, home string) *inventory.ModelApp {
	f := newFinder("mlx_lm", term)
	for _, cmd := range []string{"mlx_lm.server", "mlx_lm.generate", "mlx_lm"} {
		f.lookPath(exeName(cmd), term, gui)
		if len(f.ins) > 0 {
			break
		}
	}
	app := &inventory.ModelApp{Port: "8080"}
	if i := inventory.TerminalCopy(f.ins); i >= 0 {
		app.Path, app.Source = f.ins[i].Path, f.ins[i].Source
	}
	hubDir := ""
	if hf := term.Get("HF_HOME"); hf != "" {
		hubDir = filepath.Join(hf, "hub")
		app.DirVar = "HF_HOME"
	} else if home != "" {
		hubDir = filepath.Join(home, ".cache", "huggingface", "hub")
	}
	if hubDir != "" && exists(hubDir) {
		app.Dir = hubDir
		app.Models = scanMLXHub(hubDir)
	}
	if app.Path == "" && len(app.Models) == 0 {
		return nil
	}
	return app
}

func scanMLXHub(hubDir string) []inventory.Model {
	entries, err := os.ReadDir(hubDir)
	if err != nil {
		return nil
	}
	var models []inventory.Model
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), "models--") {
			continue
		}
		lower := strings.ToLower(e.Name())
		if !strings.Contains(lower, "mlx") {
			continue
		}
		repoDir := filepath.Join(hubDir, e.Name())
		m, ok := readMLXRepo(repoDir, e.Name())
		if ok {
			models = append(models, m)
		}
	}
	return models
}

func readMLXRepo(repoDir, dirName string) (inventory.Model, bool) {
	name := strings.TrimPrefix(dirName, "models--")
	name = strings.Replace(name, "--", "/", 1)
	m := inventory.Model{
		Name:   name,
		Format: "MLX",
		Path:   repoDir,
	}
	hasWeights := false
	_ = filepath.WalkDir(repoDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil {
			return nil
		}
		// Avoid counting symlinked snapshot blobs twice when HuggingFace stores blobs in blobs/.
		if info.Mode()&os.ModeSymlink == 0 {
			m.Size += info.Size()
			if info.ModTime().After(m.Downloaded) {
				m.Downloaded = info.ModTime()
			}
		}
		if strings.HasSuffix(d.Name(), ".safetensors") {
			hasWeights = true
		}
		if d.Name() == "config.json" && m.Family == "" {
			var cfg struct {
				ModelType    string `json:"model_type"`
				MaxPos       int    `json:"max_position_embeddings"`
				Quantization struct {
					Bits int `json:"bits"`
				} `json:"quantization"`
			}
			if json.Unmarshal([]byte(readFile(path)), &cfg) == nil {
				m.Family = cfg.ModelType
				if cfg.MaxPos > 0 {
					m.Context = cfg.MaxPos
				}
				if cfg.Quantization.Bits > 0 {
					m.Quant = strconv.Itoa(cfg.Quantization.Bits) + "bit"
				}
			}
		}
		return nil
	})
	m.Frees = m.Size
	return m, hasWeights && m.Size > 0
}

// dockerModels finds Docker Model Runner models via read-only `docker model ls`
// and `docker model ps` when Docker CLI supports the model plugin.
func dockerModels(ctx context.Context, r run.Runner, term, gui sysenv.Env) *inventory.ModelApp {
	f := newFinder("docker", term)
	f.lookPath(exeName("docker"), term, gui)
	i := inventory.TerminalCopy(f.ins)
	if i < 0 {
		return nil
	}
	in := f.ins[i]
	lsCtx, cancel := context.WithTimeout(ctx, dockerModelsTO)
	defer cancel()
	res, err := r.Run(lsCtx, run.Cmd{Args: []string{in.Path, "model", "ls"}, Env: term, Timeout: dockerModelsTO})
	if err != nil || res.ExitCode != 0 {
		return nil
	}
	app := &inventory.ModelApp{
		Path:   in.Path,
		Source: in.Source,
		Port:   "12434",
		Models: parseDockerModelLS(string(res.Stdout)),
	}
	if psRes, perr := r.Run(lsCtx, run.Cmd{Args: []string{in.Path, "model", "ps"}, Env: term, Timeout: dockerModelsTO}); perr == nil && psRes.ExitCode == 0 {
		loaded := parseDockerModelPS(string(psRes.Stdout))
		for idx := range app.Models {
			if loaded[app.Models[idx].Name] {
				app.Models[idx].Loaded = true
			}
		}
	}
	return app
}

func parseDockerModelLS(out string) []inventory.Model {
	lines := strings.Split(out, "\n")
	if len(lines) < 2 {
		return nil
	}
	headers := splitCols(lines[0])
	colIdx := map[string]int{}
	for i, h := range headers {
		colIdx[strings.ToUpper(strings.TrimSpace(h))] = i
	}
	nameCol, ok := colIdx["MODEL NAME"]
	if !ok {
		nameCol, ok = colIdx["MODEL"]
	}
	if !ok {
		return nil
	}
	var models []inventory.Model
	for _, line := range lines[1:] {
		if strings.TrimSpace(line) == "" {
			continue
		}
		cols := splitCols(line)
		if nameCol >= len(cols) || cols[nameCol] == "" {
			continue
		}
		m := inventory.Model{
			Name:   cols[nameCol],
			Format: "GGUF",
		}
		if i, ok := colIdx["PARAMETERS"]; ok && i < len(cols) {
			m.Parameters = cols[i]
		}
		if i, ok := colIdx["QUANTIZATION"]; ok && i < len(cols) {
			m.Quant = cols[i]
		}
		if i, ok := colIdx["ARCHITECTURE"]; ok && i < len(cols) {
			m.Family = cols[i]
		}
		if i, ok := colIdx["SIZE"]; ok && i < len(cols) {
			m.Size = parseHumanBytes(cols[i])
			m.Frees = m.Size
		}
		models = append(models, m)
	}
	return models
}

func parseDockerModelPS(out string) map[string]bool {
	lines := strings.Split(out, "\n")
	if len(lines) < 2 {
		return nil
	}
	res := map[string]bool{}
	for _, line := range lines[1:] {
		cols := splitCols(line)
		if len(cols) > 0 && cols[0] != "" {
			res[cols[0]] = true
		}
	}
	return res
}
