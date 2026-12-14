package server

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"

	"github.com/yueli-fx/ae-mcp/internal/bridge"
)

type receiptRequest struct {
	RequestID   string `json:"requestId" jsonschema:"The requestId used for ae_execute_script."`
	Acknowledge bool   `json:"acknowledge,omitempty" jsonschema:"Delete this receipt after the client has saved the result."`
}

var validID = regexp.MustCompile("^[0-9a-f]{32}$")

func validateReceipt(dir, id string) error {
	if dir == "" || !validID.MatchString(id) {
		return errors.New("recoverable scripts require --receipt-dir and 32 lowercase hex characters in requestId")
	}
	return os.MkdirAll(dir, 0700)
}

func publishReceipt(dir, id string, data map[string]any) error {
	f, err := os.CreateTemp(dir, ".reply-*")
	if err != nil {
		return err
	}
	if err = errors.Join(json.NewEncoder(f).Encode(data), f.Sync(), f.Close()); err == nil {
		err = os.Rename(f.Name(), filepath.Join(dir, id+".json"))
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}

func receipt(dir string, q receiptRequest) (bridge.Result, error) {
	if err := validateReceipt(dir, q.RequestID); err != nil {
		return bridge.Result{}, err
	}
	file := filepath.Join(dir, q.RequestID+".json")
	var err error
	data := make(map[string]any)
	if q.Acknowledge {
		err = os.Remove(file)
	} else {
		var raw []byte
		raw, err = os.ReadFile(file)
		if err == nil {
			err = json.Unmarshal(raw, &data)
		}
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return bridge.Result{}, err
	}
	data["available"] = err == nil
	return bridge.Result{Data: data}, nil
}
