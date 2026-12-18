package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const hello5 = `{"action":"hello","protocol":5}`

// Serve one conversation and check that the client hangs up after the last reply.
func fakeSocket(t *testing.T, packets ...string) string {
	t.Helper()
	socket := filepath.Join(t.TempDir(), "s")
	l, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLOUDY_AUTOMATION_SOCKET", socket)
	done := make(chan struct{})
	t.Cleanup(func() { l.Close(); <-done })
	go func() {
		defer close(done)
		c, err := l.Accept()
		if err != nil {
			t.Error(err)
			return
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(5 * time.Second))
		lines := bufio.NewScanner(c)
		for i := 0; i < len(packets); i += 2 {
			if !lines.Scan() || lines.Text() != packets[i] {
				t.Errorf("got %q, want %q", lines.Text(), packets[i])
				return
			}
			fmt.Fprintln(c, packets[i+1])
		}
		if lines.Scan() || lines.Err() != nil {
			t.Errorf("expected disconnect, got %q, %v", lines.Text(), lines.Err())
		}
	}()
	return socket
}

// A mismatch stops auto-connect, explicit start and startup polling at hello.
func TestProtocolMismatch(t *testing.T) {
	for _, mode := range []string{"auto", "start", "wait", "newer"} {
		t.Run(mode, func(t *testing.T) {
			reply, want := `{"protocol":4,"app":{},"state":{}}`, "Cloudy 使用协议 4，MCP 使用 5，请更新并重启 Cloudy"
			if mode == "newer" {
				reply, want = `{"protocol":6,"error":"upgrade"}`, "Cloudy 使用协议 6，MCP 使用 5，请更新并重启 MCP"
			}
			socket := fakeSocket(t, hello5, reply)
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			r := newLiveRuntime(settings{})
			defer r.close()
			var err error
			switch mode {
			case "start":
				_, err = r.session(ctx, sessionInput{Action: "start", Source: "invalid"})
			case "wait":
				_, err = waitForSocket(ctx, socket, nil)
			default:
				_, err = r.invoke(ctx, runtimeCommand("state"))
			}
			if !isProtocolError(err) || err.Error() != want || r.conn != nil {
				t.Fatalf("connection %v, error %v", r.conn, err)
			}
		})
	}
}

// Freeze the v4 hello and decoder to check what an old client can read.
func TestLegacyHello(t *testing.T) {
	const message = "Cloudy automation 5 requires cloudy-dev-mcp 5. Update the MCP server and reconnect."
	socket := fakeSocket(t, `{"action":"hello"}`, `{"protocol":5,"error":"`+message+`"}`)
	c, err := net.Dial("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	json.NewEncoder(c).Encode(struct {
		Action string `json:"action"`
	}{"hello"})
	var reply struct {
		Protocol int
		Error    string
	}
	if err := json.NewDecoder(c).Decode(&reply); err != nil || reply.Protocol != 5 || reply.Error != message {
		t.Fatalf("%+v: %v", reply, err)
	}
}

// Status and a reused start both refresh the catalog on the same socket.
func TestSessionRefresh(t *testing.T) {
	const empty = `{"protocol":5,"app":{"sources":[]}}`
	const full = `{"protocol":5,"app":{"sources":[{"id":"demo","name":"Demo","capabilities":["stream"],"extensions":{"library":1},"pages":["album"]}],"actions":[{"name":"play_song","about":"Play","sources":["demo"]}],"pages":["album"]}}`
	fakeSocket(t, hello5, empty, hello5, full, hello5, empty)
	r := newLiveRuntime(settings{})
	defer r.close()
	for i, action := range []string{"start", "status", "start"} {
		out, err := r.session(t.Context(), sessionInput{Action: action, Source: "invalid"})
		if err != nil || out["protocol"] != 5 {
			t.Fatalf("%s: %v %v", action, out, err)
		}
		info := out["app"].(appInfo)
		if i == 1 {
			if info.Sources[0].Extensions["library"] != 1 || info.Actions[0].Sources[0] != "demo" || r.conn.info.Sources[0].Pages[0] != "album" {
				t.Fatal(info)
			}
		} else if len(info.Sources) != 0 {
			t.Fatal(info)
		}
	}
}

// The tool rejects numeric IDs before dialing and preserves nested arguments and state.
func TestActionWire(t *testing.T) {
	const state = `{"track":{"source":"demo","id":"00:曲"},"extra":[9007199254740993]}`
	fakeSocket(t, hello5, `{"protocol":5,"app":{}}`, `{"action":"play_song","source":"demo","id":"00:曲","args":{"nested":[{"id":"9007199254740993"}]}}`, `{"state":`+state+`}`)
	ctx := t.Context()
	r := newLiveRuntime(settings{})
	defer r.close()
	impl := &mcp.Implementation{Name: "test", Version: "1"}
	server := mcp.NewServer(impl, nil)
	addRuntimeTools(server, r)
	a, b := mcp.NewInMemoryTransports()
	ss, err := server.Connect(ctx, a, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	client, err := mcp.NewClient(impl, nil).Connect(ctx, b, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	params := &mcp.CallToolParams{Name: "app_action", Arguments: map[string]any{"action": "play_song", "source": "demo", "id": 7}}
	if result, err := client.CallTool(ctx, params); err != nil || !result.IsError || !strings.Contains(result.Content[0].(*mcp.TextContent).Text, "id") {
		t.Fatalf("numeric id: %v %v", result, err)
	}
	params.Arguments = map[string]any{"action": "play_song", "source": "demo", "id": "00:曲", "args": map[string]any{"nested": []any{map[string]string{"id": "9007199254740993"}}}}
	result, err := client.CallTool(ctx, params)
	if err != nil || result.IsError {
		t.Fatalf("%v %v", result, err)
	}
	got := result.Content[0].(*mcp.TextContent).Text
	if got != state {
		t.Fatal(got)
	}
}
