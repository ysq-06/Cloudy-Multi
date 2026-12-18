package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A Cloudy does not take the socket another listens on (a test build beside
// the listener's own took it, and the MCP server lost theirs), but takes
// over one left by a Cloudy that did not quit cleanly.
func TestTakeSocketLeavesALiveOne(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.sock")
	live, err := net.Listen("unix", path)
	if err != nil {
		t.Skip("no unix sockets here:", err)
	}
	go func() {
		for {
			c, err := live.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	if ln, err := takeSocket(path); !errors.Is(err, errSocketTaken) {
		if ln != nil {
			ln.Close()
		}
		t.Fatalf("took a live socket: %v", err)
	}
	if c, err := net.Dial("unix", path); err != nil {
		t.Fatalf("the live one no longer answers: %v", err)
	} else {
		c.Close()
	}
	live.Close()
	// Left behind as a file, answering nothing.
	os.WriteFile(path, nil, 0o600)
	ln, err := takeSocket(path)
	if err != nil {
		t.Fatalf("did not take over a dead socket: %v", err)
	}
	ln.Close()
}

// A connection is served once it greets with hello of this version: an
// MCP server of another, or a request before hello, is told to update,
// and nothing it asks is carried out, quit least of all. An ID goes on as
// the string it was, and a number in its place is refused.
func TestAutomationHandshake(t *testing.T) {
	old := isolatedProfile
	isolatedProfile = true
	defer func() { isolatedProfile = old }()
	var done []automationRequest
	quits := 0
	do := func(req automationRequest) (automationResponse, error) {
		done = append(done, req)
		switch req.Action {
		case "hello":
			return automationResponse{Protocol: automationProtocol, App: &automationApp{Name: "Cloudy"}}, nil
		case "fail":
			return automationResponse{}, errors.New("stale_target: it changed")
		}
		return automationResponse{}, nil
	}
	lines := []string{
		`{"action":"state"}`,
		`{"action":"quit"}`,
		`{"action":"hello"}`, // an MCP server of protocol 4
		`{"action":"hello","protocol":4}`,
		`{"action":"hello","protocol":5}`,
		`{"action":"play_song","source":"demo","id":9007199254740993}`,
		`{"action":"play_song","source":"demo","id":"9007199254740993"}`,
		`{"action":"play_song","source":"demo","id":"0007"}`,
		`not json`,
		`{"action":"quit","id":7}`,
		`{"action":"hello","protocol":6}`,
		`{"action":"state"}`,
		`{"action":"hello","protocol":5}`,
		`{"action":"fail"}`,
		`{"action":"quit"}`,
		`{"action":"state"}`, // after quitting: not read
	}
	var out bytes.Buffer
	serveAutomationLines(strings.NewReader(strings.Join(lines, "\n")), &out, do, func() { quits++ })
	answers := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	if len(answers) != len(lines)-1 {
		t.Fatalf("%d answers to %d lines:\n%s", len(answers), len(lines), out.String())
	}
	mismatch := `{"protocol":5,"error":"Cloudy automation 5 requires cloudy-dev-mcp 5. Update the MCP server and reconnect."}`
	for _, i := range []int{0, 1, 2, 3, 10, 11} {
		if answers[i] != mismatch {
			t.Errorf("line %d answered %s", i, answers[i])
		}
	}
	for _, i := range []int{5, 8, 9} {
		var resp automationResponse
		if json.Unmarshal([]byte(answers[i]), &resp) != nil || !strings.HasPrefix(resp.Error, "invalid_args:") {
			t.Errorf("line %d answered %s", i, answers[i])
		}
	}
	if !strings.Contains(answers[5], "id") || !strings.Contains(answers[13], "stale_target: it changed") {
		t.Errorf("answers %s, %s", answers[5], answers[13])
	}
	var actions, ids []string
	for _, req := range done {
		actions, ids = append(actions, req.Action), append(ids, req.ID)
	}
	if !slices.Equal(actions, []string{"hello", "play_song", "play_song", "hello", "fail", "quit"}) || ids[1] != "9007199254740993" || ids[2] != "0007" {
		t.Fatalf("carried out %v %q", actions, ids)
	}
	if quits != 1 {
		t.Fatalf("quit %d times", quits)
	}

	// The listener's own Cloudy, or a quit refused, does not quit.
	for _, isolated := range []bool{false, true} {
		isolatedProfile = isolated
		refuse := func(req automationRequest) (automationResponse, error) {
			if req.Action == "quit" && isolated {
				return automationResponse{}, errors.New("refused")
			}
			return automationResponse{Protocol: automationProtocol}, nil
		}
		serveAutomationLines(strings.NewReader("{\"action\":\"hello\",\"protocol\":5}\n{\"action\":\"quit\"}"), io.Discard, refuse, func() { quits++ })
		if quits != 1 {
			t.Fatalf("quit with isolated=%t", isolated)
		}
	}
}
