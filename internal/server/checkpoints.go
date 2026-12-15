package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/yueli-fx/ae-mcp/internal/bridge"
)

type collectionRequest struct {
	Collection string `json:"collection,omitempty" jsonschema:"Optional stable workspace ID, not a path. Use the same value to save, list and restore."`
}
type checkpointRequest struct {
	collectionRequest
	Project string `json:"project"`
	Label   string `json:"label" jsonschema:"Short version name, up to 100 characters."`
}
type restoreRequest struct {
	collectionRequest
	Project  string `json:"project"`
	ID       string `json:"id" jsonschema:"Checkpoint ID from ae_checkpoints."`
	OpenCopy bool   `json:"openCopy,omitempty" jsonschema:"Switch AE to the new file. Requires a saved, clean active document and user confirmation. Otherwise only create the copy."`
}

type checkpointInfo struct {
	ID           string `json:"id"`
	Label        string `json:"label"`
	CreatedAt    string `json:"createdAt"`
	OriginalPath string `json:"originalPath"`
	Bytes        int64  `json:"bytes"`
	SHA256       string `json:"sha256"`
}

func (q collectionRequest) folder(base string) string {
	key := sha256.Sum256([]byte(q.Collection))
	return filepath.Join(base, "Backups", hex.EncodeToString(key[:12]))
}

func readInfo(dir, id string) (checkpointInfo, error) {
	var info checkpointInfo
	if !validID.MatchString(id) {
		return info, errors.New("invalid checkpoint ID")
	}
	b, err := os.ReadFile(filepath.Join(dir, id+".json"))
	if err != nil {
		return info, err
	}
	if json.Unmarshal(b, &info) != nil || info.ID != id || info.Bytes <= 0 || len(info.SHA256) != 64 {
		return info, errors.New("invalid checkpoint metadata for " + id)
	}
	return info, nil
}

func copyVersion(dir, id string, out io.Writer) (int64, string, error) {
	f, err := os.Open(filepath.Join(dir, id+".aep"))
	if err != nil {
		return 0, "", err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, h), f)
	if err == nil && n == 0 {
		err = errors.New("AE produced an empty project copy")
	}
	return n, hex.EncodeToString(h.Sum(nil)), err
}

func registerCheckpoints(s *mcp.Server, host Backend, base string) {
	register(s, "checkpoint", "Save the active project, including unsaved edits, to a separate AEP version. Does not save over or switch the active document. External media are still linked.", false, false, false,
		func(ctx context.Context, q checkpointRequest) (bridge.Result, error) {
			q.Label = strings.TrimSpace(q.Label)
			if q.Label == "" || utf8.RuneCountInString(q.Label) > 100 {
				return bridge.Result{}, errors.New("choose a version name of 1–100 characters")
			}
			dir := q.folder(base)
			if err := os.MkdirAll(dir, 0700); err != nil {
				return bridge.Result{}, err
			}
			var token [16]byte
			rand.Read(token[:])
			id := hex.EncodeToString(token[:])
			file := filepath.Join(dir, id+".aep")
			session, _, _ := strings.Cut(q.Project, "/")
			reply, err := host.Call(ctx, session, "checkpoint", map[string]string{"project": q.Project, "path": file})
			if err != nil {
				return bridge.Result{}, fmt.Errorf("AE could not confirm the version at %s: %w", file, err)
			}
			n, digest, err := copyVersion(dir, id, io.Discard)
			if err != nil {
				return bridge.Result{}, err
			}
			path, _ := reply.Data["path"].(string)
			info := checkpointInfo{id, q.Label, time.Now().UTC().Format(time.RFC3339Nano), path, n, digest}
			data, err := json.Marshal(info)
			if err != nil {
				return bridge.Result{}, err
			}
			meta := filepath.Join(dir, id+".json")
			if err = os.WriteFile(meta+".tmp", data, 0600); err == nil {
				err = os.Rename(meta+".tmp", meta)
			}
			if err != nil {
				return bridge.Result{}, fmt.Errorf("AEP saved at %s but could not record the version: %w", file, err)
			}
			return bridge.Result{Data: map[string]any{"checkpoint": info, "path": file}}, nil
		})
	register(s, "checkpoints", "List saved versions in this collection, newest first. Does not open or change any AE project.", true, false, false,
		func(ctx context.Context, q collectionRequest) (bridge.Result, error) {
			dir := q.folder(base)
			files, err := os.ReadDir(dir)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return bridge.Result{}, err
			}
			list := []checkpointInfo{}
			for _, file := range files {
				id, ok := strings.CutSuffix(file.Name(), ".json")
				if !ok || !validID.MatchString(id) {
					continue
				}
				info, err := readInfo(dir, id)
				if err != nil {
					return bridge.Result{}, err
				}
				list = append(list, info)
			}
			sort.Slice(list, func(i, j int) bool { return list[i].CreatedAt > list[j].CreatedAt })
			return bridge.Result{Data: map[string]any{"checkpoints": list, "directory": dir}}, nil
		})
	register(s, "restore_checkpoint", "Verify a saved version and create a new editable AEP under Projects, never overwriting the current file or the version. Only openCopy:true switches AE. Do not switch without user approval.", false, true, false,
		func(ctx context.Context, q restoreRequest) (bridge.Result, error) {
			dir := q.folder(base)
			info, err := readInfo(dir, q.ID)
			if err != nil {
				return bridge.Result{}, err
			}
			session, _, _ := strings.Cut(q.Project, "/")
			current, err := host.Call(ctx, session, "project", map[string]int{"offset": 0, "limit": 1})
			if err != nil {
				return bridge.Result{}, err
			}
			if current.Data["project"] != q.Project {
				return bridge.Result{}, errors.New("the AE project changed; check the active project before restoring")
			}
			if q.OpenCopy && current.Data["modified"] != false {
				return bridge.Result{}, errors.New("save current edits before opening a version, or use openCopy:false to create a separate file")
			}
			folder := filepath.Join(base, "Projects")
			if err = os.MkdirAll(folder, 0700); err != nil {
				return bridge.Result{}, err
			}
			f, err := os.CreateTemp(folder, "Restored-"+time.Now().Format("20060102-150405")+"-*.aep")
			if err != nil {
				return bridge.Result{}, err
			}
			n, digest, err := copyVersion(dir, q.ID, f)
			err = errors.Join(err, f.Sync(), f.Close())
			if err == nil && (n != info.Bytes || digest != info.SHA256) {
				err = errors.New("the checkpoint file has changed; its integrity could not be verified")
			}
			if err != nil {
				return bridge.Result{}, errors.Join(err, os.Remove(f.Name()))
			}
			project := q.Project
			if q.OpenCopy {
				result, err := host.Call(ctx, session, "open_checkpoint", map[string]string{"project": q.Project, "path": f.Name()})
				if err != nil {
					return bridge.Result{}, fmt.Errorf("restored to %s; check AE before opening again: %w", f.Name(), err)
				}
				project, _ = result.Data["project"].(string)
				if project == "" || project == q.Project {
					return bridge.Result{}, fmt.Errorf("AE did not confirm opening %s", f.Name())
				}
			}
			return bridge.Result{Data: map[string]any{"project": project, "path": f.Name(), "opened": q.OpenCopy, "checkpoint": info}}, nil
		})
}
