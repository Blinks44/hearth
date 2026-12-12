package sysenv

import (
	"sync"

	"golang.org/x/sys/windows"
)

var currentUserSID = sync.OnceValue(func() *windows.SID {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil
	}
	return u.User.Sid
})

// OwnProcess reports whether pid belongs to the current Windows user.
func OwnProcess(pid int32) bool {
	selfSID := currentUserSID()
	if selfSID == nil || pid <= 0 {
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer func() { _ = windows.CloseHandle(h) }()

	var tok windows.Token
	if err := windows.OpenProcessToken(h, windows.TOKEN_QUERY, &tok); err != nil {
		return false
	}
	defer func() { _ = tok.Close() }()

	tu, err := tok.GetTokenUser()
	return err == nil && tu != nil && tu.User.Sid != nil && windows.EqualSid(selfSID, tu.User.Sid)
}
