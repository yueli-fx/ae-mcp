package bridge

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"testing"
	"time"
)

const testSession = "123-25.1.0-0000000000000000"

func TestCancelWhileConnectingNeverWrites(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	client, peer := net.Pipe()
	defer peer.Close()
	// Simulate cancellation racing with a successful late connection.
	dial := func(ctx context.Context, _ Session) (net.Conn, error) {
		cancel()
		if !errors.Is(ctx.Err(), context.Canceled) {
			t.Fatal("connection was detached before the send boundary")
		}
		return client, nil
	}
	_, err := (Local{Timeout: time.Second}).exchange(ctx, testSession, "edit_v6", nil, true, dial)
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if n, err := peer.Read(make([]byte, 1)); n != 0 || !errors.Is(err, io.EOF) {
		t.Fatal("unexpected dispatch", n, err)
	}
}

func TestCommitWaitsForReplyAfterClientCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	client, peer := net.Pipe()
	defer peer.Close()
	_ = peer.SetDeadline(time.Now().Add(4 * time.Second))
	done := make(chan error, 1)
	go func() {
		out, err := (Local{Timeout: 3 * time.Second}).exchange(ctx, testSession, "edit_v6", nil, true,
			func(context.Context, Session) (net.Conn, error) { return client, nil })
		if err == nil && out.Data["status"] != "succeeded" {
			err = errors.New("lost AE write result")
		}
		done <- err
	}()
	var n uint32
	if err := binary.Read(peer, binary.BigEndian, &n); err != nil {
		t.Fatal(err)
	}
	if _, err := io.CopyN(io.Discard, peer, int64(n)); err != nil {
		t.Fatal(err)
	}
	cancel()
	reply := []byte(`{"status":"succeeded","pixelBytes":0}`)
	if err := binary.Write(peer, binary.BigEndian, uint32(len(reply))); err != nil {
		t.Fatal(err)
	}
	if _, err := peer.Write(reply); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestCommitStillHasDeadline(t *testing.T) {
	client, peer := net.Pipe()
	defer peer.Close()
	_, err := (Local{Timeout: 100 * time.Millisecond}).exchange(t.Context(), testSession, "script_v6", nil, true,
		func(context.Context, Session) (net.Conn, error) { return client, nil })
	var uncertain UncertainError
	if !errors.As(err, &uncertain) {
		t.Fatalf("unconfirmed send should remain uncertain: %v", err)
	}
}
