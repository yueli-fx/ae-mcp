package bridge

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"strings"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

const pipeRoot = `\\.\pipe\`

func endpoints() ([]string, error) {
	pattern, err := windows.UTF16PtrFromString(pipeRoot + "*")
	if err != nil {
		return nil, err
	}
	var entry windows.Win32finddata
	h, err := windows.FindFirstFile(pattern, &entry)
	if err != nil {
		return nil, err
	}
	defer windows.FindClose(h)
	var names []string
	for {
		name := windows.UTF16ToString(entry.FileName[:])
		if strings.HasPrefix(name, prefix) {
			names = append(names, name)
		}
		err = windows.FindNextFile(h, &entry)
		if errors.Is(err, windows.ERROR_NO_MORE_FILES) {
			return names, nil
		}
		if err != nil {
			return nil, err
		}
	}
}

func live(s Session) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(s.PID))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	name := make([]uint16, 32768)
	n := uint32(len(name))
	if windows.QueryFullProcessImageName(h, 0, &name[0], &n) != nil ||
		!strings.EqualFold(filepath.Base(windows.UTF16ToString(name[:n])), "AfterFX.exe") {
		return false
	}
	var token windows.Token
	if windows.OpenProcessToken(h, windows.TOKEN_QUERY, &token) != nil {
		return false
	}
	defer token.Close()
	owner, err := token.GetTokenUser()
	if err != nil {
		return false
	}
	current, err := windows.GetCurrentProcessToken().GetTokenUser()
	return err == nil && owner.User.Sid.Equals(current.User.Sid)
}

func dial(ctx context.Context, s Session) (net.Conn, error) {
	if !live(s) {
		return nil, errors.New("the selected After Effects process is no longer available")
	}
	pipe, err := winio.DialPipeContext(ctx, pipeRoot+prefix+s.ID)
	if err != nil {
		return nil, err
	}
	handle, ok := pipe.(interface{ Fd() uintptr })
	var pid uint32
	if !ok || windows.GetNamedPipeServerProcessId(windows.Handle(handle.Fd()), &pid) != nil || int(pid) != s.PID {
		pipe.Close()
		return nil, errors.New("AE pipe owner mismatch")
	}
	return pipe, nil
}
