// ae-mcp is a local stdio MCP server. No AE interaction occurs at startup.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/yueli-fx/ae-mcp/internal/bridge"
	"github.com/yueli-fx/ae-mcp/internal/server"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	var backend bridge.Local
	var opts server.Options
	var doctor, version bool
	flag.BoolVar(&version, "version", false, "print server version and exit")
	flag.BoolVar(&doctor, "doctor", false, "list plugin instances and exit; with -pid also read that project")
	flag.IntVar(&backend.PID, "pid", 0, "restrict sessions to one After Effects process")
	flag.DurationVar(&backend.Timeout, "timeout", 20*time.Second, "deadline for one plugin operation; never replays timed-out writes")
	flag.BoolVar(&opts.Edit, "allow-edits", false, "enable guarded layer edits and native creation tools")
	flag.BoolVar(&opts.Scripts, "allow-scripts", false, "replace the two native creation tools with unrestricted ExtendScript execution (requires --allow-edits)")
	flag.StringVar(&opts.ScriptDir, "script-dir", "", "absolute directory to retain all submitted scripts, even on failure")
	flag.StringVar(&opts.ReceiptDir, "receipt-dir", "", "absolute directory for durable edit and script results (requires --allow-edits)")
	flag.StringVar(&opts.ProjectDir, "project-dir", "", "absolute workspace for Backups, Projects and Rehearsals (requires --allow-edits)")
	flag.Parse()
	if flag.NArg() != 0 || backend.Timeout <= 0 || backend.PID < 0 {
		return errors.New("invalid options, see --help")
	}
	if version {
		fmt.Println(server.Version)
		return nil
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if doctor {
		list, err := backend.Sessions()
		if err != nil {
			return err
		}
		if len(list) == 0 {
			return errors.New("no matching AE instance. Install the plugin in this AE version and restart After Effects")
		}
		if backend.PID == 0 {
			return json.NewEncoder(os.Stdout).Encode(list)
		}
		if len(list) != 1 {
			return errors.New("multiple plugins in the same AE process, check installed copies")
		}
		r, err := backend.Call(ctx, list[0].ID, "project", map[string]int{"offset": 0, "limit": 1})
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"session": list[0], "pluginVersion": r.Data["pluginVersion"], "itemCount": r.Data["itemCount"]})
	}
	if opts.ReceiptDir != "" && (!opts.Edit || !filepath.IsAbs(opts.ReceiptDir)) {
		return errors.New("--receipt-dir requires --allow-edits and an absolute path")
	}
	if opts.ProjectDir != "" && (!opts.Edit || !filepath.IsAbs(opts.ProjectDir)) {
		return errors.New("--project-dir requires --allow-edits and an absolute path")
	}
	if opts.Scripts {
		if !opts.Edit {
			return errors.New("--allow-scripts requires --allow-edits")
		}
		if opts.ScriptDir == "" {
			base := os.Getenv("LOCALAPPDATA")
			if runtime.GOOS == "darwin" {
				var err error
				base, err = os.UserConfigDir()
				if err != nil {
					return err
				}
			}
			opts.ScriptDir = filepath.Join(base, "Yueli", "YueliAEMCP", "Scripts")
		}
		if !filepath.IsAbs(opts.ScriptDir) {
			return errors.New("set --script-dir to an absolute path")
		}
	}
	return server.New(backend, opts).Run(ctx, &mcp.StdioTransport{})
}
