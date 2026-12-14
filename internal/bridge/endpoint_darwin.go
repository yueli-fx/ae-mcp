package bridge

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

func dir() string { return fmt.Sprintf("/tmp/yueli-aemcp-%d", os.Geteuid()) }

func privateDir() error {
	info, err := os.Lstat(dir())
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm()&0077 != 0 || int(info.Sys().(*syscall.Stat_t).Uid) != os.Geteuid() {
		return errors.New("AE socket directory must be private and owned by this user")
	}
	return nil
}

func endpoints() ([]string, error) {
	if err := privateDir(); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir())
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if e.Type()&os.ModeSocket != 0 && strings.HasPrefix(e.Name(), prefix) {
			names = append(names, e.Name())
		}
	}
	return names, nil
}

func live(s Session) bool {
	proc, err := unix.SysctlKinfoProc("kern.proc.pid", s.PID)
	if err != nil || proc.Proc.P_pid != int32(s.PID) || int(proc.Eproc.Ucred.Uid) != os.Geteuid() {
		return false
	}
	return strings.HasPrefix(unix.ByteSliceToString(proc.Proc.P_comm[:]), "After Effects")
}

func dial(ctx context.Context, s Session) (net.Conn, error) {
	if err := privateDir(); err != nil {
		return nil, err
	}
	if !live(s) {
		return nil, errors.New("the selected After Effects process is no longer available")
	}
	c, err := (&net.Dialer{}).DialContext(ctx, "unix", filepath.Join(dir(), prefix+s.ID))
	if err != nil {
		return nil, err
	}
	raw, err := c.(*net.UnixConn).SyscallConn()
	if err != nil {
		c.Close()
		return nil, err
	}
	var pid int
	var sockErr error
	err = raw.Control(func(fd uintptr) {
		pid, sockErr = unix.GetsockoptInt(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERPID)
	})
	if err != nil || sockErr != nil || pid != s.PID {
		c.Close()
		return nil, errors.New("AE socket owner mismatch")
	}
	return c, nil
}
