package cli_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/norlinga/trellis/internal/cli"
)

// The test binary doubles as the trellis command, so that clients can talk to
// a real process over real pipes.
func TestMain(m *testing.M) {
	if os.Getenv("TRELLIS_TEST_COMMAND") != "" {
		if err := cli.Execute(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func trellisCommand(args ...string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(os.Environ(), "TRELLIS_TEST_COMMAND=1")
	return cmd
}

func treeDigest(t *testing.T, root string) string {
	t.Helper()
	h := sha256.New()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		fmt.Fprintln(h, path, info.Mode(), info.ModTime().UnixNano())
		if d.Type().IsRegular() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			h.Write(data)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

func TestMcpClient(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "a.go"), "source")
	writeFile(t, filepath.Join(root, "a.go.trellis"), provFoo)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := trellisCommand("mcp", "--root", root)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	client := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &sdk.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if info := session.InitializeResult(); info.ServerInfo.Name != "trellis" || info.Instructions == "" {
		t.Fatalf("initialize: %+v", info)
	}
	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range tools.Tools {
		names = append(names, tool.Name)
		if !tool.Annotations.ReadOnlyHint || tool.OutputSchema == nil {
			t.Fatalf("tool: %+v", tool)
		}
	}
	if got := strings.Join(names, " "); got != "trellis_check trellis_context trellis_impact trellis_review trellis_search trellis_workspace" {
		t.Fatalf("tools: %s", got)
	}
	callTool := func(name string, arguments map[string]any) (*sdk.CallToolResult, map[string]any) {
		t.Helper()
		result, err := session.CallTool(ctx, &sdk.CallToolParams{Name: name, Arguments: arguments})
		if err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(result.StructuredContent)
		if err != nil {
			t.Fatal(err)
		}
		var body map[string]any
		_ = json.Unmarshal(data, &body)
		return result, body
	}
	call := func(path string) (*sdk.CallToolResult, map[string]any) {
		t.Helper()
		return callTool("trellis_context", map[string]any{"path": path})
	}
	status := func(body map[string]any) any { return body["review"].(map[string]any)["status"] }

	before := treeDigest(t, root)
	result, body := call("a.go")
	if result.IsError || status(body) != "untracked" || body["contract"].(map[string]any)["text"] != provFoo {
		t.Fatalf("context: %+v", body)
	}
	for _, path := range []string{"../a.go", "/etc/passwd", ""} {
		if result, _ := call(path); !result.IsError {
			t.Fatalf("%q accepted", path)
		}
	}
	handle := body["provides"].([]any)[0].(map[string]any)["handle"]
	if result, body := callTool("trellis_search", map[string]any{"query": handle}); result.IsError || len(body["matches"].([]any)) != 1 {
		t.Fatalf("search: %+v", body)
	}
	if result, body := callTool("trellis_impact", map[string]any{"handle": handle}); result.IsError || body["state"] != "resolved" {
		t.Fatalf("impact: %+v", body)
	}
	if result, body := callTool("trellis_check", map[string]any{}); result.IsError || body["tests"] != "not_run" {
		t.Fatalf("check: %+v", body)
	}
	if result, body := callTool("trellis_workspace", map[string]any{}); result.IsError || body["contracts"] != 1.0 {
		t.Fatalf("workspace: %+v", body)
	}
	for name, arguments := range map[string]map[string]any{
		"trellis_search": {"query": ""}, "trellis_impact": {"handle": "not a handle"},
		"trellis_review": {"base": "missing"}, "trellis_check": {"scope": "nowhere"},
	} {
		if result, _ := callTool(name, arguments); !result.IsError {
			t.Fatalf("%s accepted %v", name, arguments)
		}
	}
	if treeDigest(t, root) != before {
		t.Fatal("a read changed the workspace")
	}
	if _, _, err := run(t, "reconcile", filepath.Join(root, "a.go"), "--init", "--reason", "Checked"); err != nil {
		t.Fatal(err)
	}
	if _, body := call("a.go"); status(body) != "current" {
		t.Fatalf("external review not seen: %v", status(body))
	}
	if err := session.Close(); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	if !cmd.ProcessState.Success() || stderr.Len() != 0 {
		t.Fatalf("exit %v, stderr %q", cmd.ProcessState, stderr.String())
	}
}

func TestMcpStartupAndSignal(t *testing.T) {
	for _, args := range [][]string{{"mcp"}, {"mcp", "--root", filepath.Join(t.TempDir(), "absent")}} {
		var stdout, stderr bytes.Buffer
		cmd := trellisCommand(args...)
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		if err := cmd.Run(); err == nil || stdout.Len() != 0 || stderr.Len() == 0 {
			t.Fatalf("%v: err %v, stdout %q, stderr %q", args, err, stdout.String(), stderr.String())
		}
	}
	cmd := trellisCommand("mcp", "--root", t.TempDir())
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer stdin.Close()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	fmt.Fprintln(stdin, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"raw","version":"1"}}}`)
	buf := make([]byte, 4096)
	n, err := stdout.Read(buf)
	if err != nil || !strings.HasPrefix(string(buf[:n]), `{"jsonrpc":"2.0"`) {
		t.Fatalf("stdout must carry only protocol messages: %q %v", buf[:n], err)
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("signal shutdown: %v", err)
		}
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("server ignored SIGTERM")
	}
}
