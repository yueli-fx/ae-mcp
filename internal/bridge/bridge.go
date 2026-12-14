// Package bridge speaks the versioned local protocol to a single AE host at a
// time. It does not depend on MCP, an AI provider, or a desktop application.
package bridge

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const prefix = "Yueli.AEMCP.1."
const maxJSON = 4 << 20

var sessionID = regexp.MustCompile(`^([1-9][0-9]{0,9})-([0-9]+(?:\.[0-9]+){1,3})-[a-f0-9]{16}$`)

type Session struct {
	ID      string `json:"session"`
	PID     int    `json:"pid"`
	Version string `json:"aeVersion"`
}

type Result struct {
	Data  map[string]any
	Image *image.NRGBA
}

type Local struct {
	Timeout time.Duration
	PID     int // Optional process restriction, enforced before every call.
}

func parseSession(name string) (Session, bool) {
	match := sessionID.FindStringSubmatch(name)
	if match == nil {
		return Session{}, false
	}
	n, err := strconv.ParseUint(match[1], 10, 31)
	return Session{ID: name, PID: int(n), Version: match[2]}, err == nil
}

func (l Local) Sessions() ([]Session, error) {
	names, err := endpoints()
	if err != nil {
		return nil, err
	}
	sessions := []Session{}
	for _, name := range names {
		id, found := strings.CutPrefix(name, prefix)
		if !found {
			continue
		}
		s, ok := parseSession(id)
		if ok && (l.PID == 0 || l.PID == s.PID) && live(s) {
			sessions = append(sessions, s)
		}
	}
	sort.Slice(sessions, func(i, j int) bool { return sessions[i].PID < sessions[j].PID })
	return sessions, nil
}

func (l Local) Call(ctx context.Context, id, op string, args any) (Result, error) {
	s, ok := parseSession(id)
	if !ok || (l.PID != 0 && s.PID != l.PID) {
		return Result{}, errors.New("invalid or excluded AE session. Use ae_sessions to choose a running instance")
	}
	payload, err := json.Marshal(struct {
		Session string `json:"session"`
		Op      string `json:"op"`
		Args    any    `json:"args"`
	}{id, op, args})
	if err != nil {
		return Result{}, err
	}
	if len(payload) > maxJSON {
		return Result{}, errors.New("AE request exceeds 4 MiB. Split this operation")
	}

	ctx, cancel := context.WithTimeout(ctx, l.Timeout)
	defer cancel()
	conn, err := dial(ctx, s)
	if err != nil {
		return Result{}, fmt.Errorf("cannot connect to AE %d. Check ae_sessions and close any open AE dialogs: %w", s.PID, err)
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return Result{}, err
	}

	frame := make([]byte, 4+len(payload))
	binary.BigEndian.PutUint32(frame, uint32(len(payload)))
	copy(frame[4:], payload)
	if _, err = conn.Write(frame); err != nil {
		return Result{}, fmt.Errorf("could not send the complete AE request: %w", err)
	}
	result, err := readReply(conn)
	if err != nil {
		return Result{}, fmt.Errorf("AE did not return a complete reply (operation timeout %v). Check AE before repeating a write. No automatic retry: %w", l.Timeout, err)
	}
	if detail, ok := result.Data["error"].(string); ok {
		return Result{}, errors.New(detail)
	}
	return result, nil
}

func readReply(r io.Reader) (Result, error) {
	var n uint32
	if err := binary.Read(r, binary.BigEndian, &n); err != nil {
		return Result{}, err
	}
	if n == 0 || n > maxJSON {
		return Result{}, errors.New("invalid AE response size")
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return Result{}, err
	}
	var result Result
	if err := json.Unmarshal(buf, &result.Data); err != nil {
		return Result{}, err
	}
	size, ok := result.Data["pixelBytes"].(float64)
	if !ok {
		return Result{}, errors.New("missing AE frame size")
	}
	delete(result.Data, "pixelBytes")
	if size != 0 {
		w, _ := result.Data["width"].(float64)
		h, _ := result.Data["height"].(float64)
		if w < 1 || h < 1 || w > 1920 || h > 1920 || w != float64(int(w)) || h != float64(int(h)) || size != w*h*4 {
			return Result{}, errors.New("invalid AE preview size")
		}
		result.Image = image.NewNRGBA(image.Rect(0, 0, int(w), int(h)))
		if _, err := io.ReadFull(r, result.Image.Pix); err != nil {
			return Result{}, err
		}
	}
	return result, nil
}
