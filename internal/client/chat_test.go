package client

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/pion/webrtc/v5"

	"LightRDP/internal/peer"
)

const (
	helperEnv       = "LIGHTRDP_TEST_HELPER"
	helperServerEnv = "LIGHTRDP_TEST_SERVER"
	helperIDEnv     = "LIGHTRDP_TEST_ID"
	helperTimeout   = 30 * time.Second
	chatReply       = "hi\x1b[31m\u202e!\r"
)

func TestSanitize(t *testing.T) {
	cases := []struct {
		name, in, want string
	}{
		{"plain text", "héllo, wörld", "héllo, wörld"},
		{"tab", "a\tb", "a\tb"},
		{"carriage return", "a\rb", "ab"},
		{"newline", "a\nb", "ab"},
		{"ansi escape", "\x1b[31mred\x1b[0m", "[31mred[0m"},
		{"null and bell", "a\x00b\x07c", "abc"},
		{"delete and c1 control", "a\x7fb\u0085c", "abc"},
		{"bidi embedding and override", "a\u202ab\u202bc\u202cd\u202de\u202ef", "abcdef"},
		{"bidi isolates", "a\u2066b\u2067c\u2068d\u2069e", "abcde"},
		{"next to bidi range", "\u2029\u202f\u2065\u206a", "\u2029\u202f\u2065\u206a"},
		{"empty", "", ""},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := sanitize(c.in); got != c.want {
				t.Fatalf("Expected sanitize(%q) = %q, got: %q", c.in, c.want, got)
			}
		})
	}
}

func TestChatOpensOnlyAfterBothConfirmations(t *testing.T) {
	cmd := helperCommand(t, "chat")
	stdinWriter, err := cmd.StdinPipe()
	if err != nil {
		t.Fatalf("Expected stdin pipe, got: %v", err)
	}
	stdout := startHelper(t, cmd)
	stderr := cmd.Stderr.(*bytes.Buffer)

	waitForLine(t, stdout, "waiting for local confirmation")
	if _, err := io.WriteString(stdinWriter, "typed before confirmation\n"); err != nil {
		t.Fatalf("Expected stdin written, got: %v", err)
	}

	waitForLine(t, stdout, "DataChannel 'chat' open! Type messages:")

	if _, err := io.WriteString(stdinWriter, "  hello  \n\n   \nworld\n"); err != nil {
		t.Fatalf("Expected stdin written, got: %v", err)
	}

	seen := waitForLine(t, stdout, "< "+sanitize(chatReply))
	for _, line := range seen {
		if strings.HasPrefix(line, "< ") {
			t.Fatalf("Expected no chat printed before the reply, got: %q", line)
		}
	}

	_ = stdinWriter.Close()
	stopHelper(cmd)

	out := stderr.String()
	if strings.Contains(out, "DATA RACE") {
		t.Fatalf("Expected no data race in helper, got: %s", out)
	}
	want := "received \"" + safetyCodeConfirmedMessage + "\"\nreceived \"hello\"\nreceived \"world\"\n"
	if !strings.HasPrefix(out, want) {
		t.Fatalf("Expected helper to receive exactly %q, got: %q", want, out)
	}
}

func confirmationMessage() webrtc.DataChannelMessage {
	return webrtc.DataChannelMessage{IsString: true, Data: []byte(safetyCodeConfirmedMessage)}
}

func TestChatIgnoresConfirmationBeforeHandshake(t *testing.T) {
	c := &chat{}

	c.onMessage(confirmationMessage())

	if c.remoteConfirmed {
		t.Fatal("Expected confirmation before the handshake ignored, got: confirmed")
	}
}

func TestChatIgnoresMessagesAfterHandshakeFailed(t *testing.T) {
	var results []safetyHandshakeResult
	c := &chat{report: func(result safetyHandshakeResult) { results = append(results, result) }}

	c.onMessage(webrtc.DataChannelMessage{IsString: true, Data: []byte(revealMessagePrefix + "00")})
	if len(results) != 1 || results[0].chat != c || results[0].err == nil || results[0].err.Error() != handshakeFailedError+"invalid reveal" {
		t.Fatalf("Expected one 'invalid reveal' failure, got: %+v", results)
	}

	c.handshake.done = true
	c.onMessage(confirmationMessage())
	c.onMessage(webrtc.DataChannelMessage{IsString: true, Data: []byte(commitMessagePrefix + "00")})
	if c.remoteConfirmed || len(results) != 1 {
		t.Fatalf("Expected messages after the failure ignored, got: confirmed %v, results %+v", c.remoteConfirmed, results)
	}
}

func TestHelperProcess(t *testing.T) {
	switch os.Getenv(helperEnv) {
	case "chat":
		runChatHelper(t)
	case "host":
		runSessionHelper(t, "host1", "")
	case "join":
		runSessionHelper(t, os.Getenv(helperIDEnv), "host1")
	}
}

func runChatHelper(t *testing.T) {
	stdinLines()

	local, err := peer.New(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("Expected local peer, got: %v", err)
	}
	defer func() { _ = local.Close() }()

	remote, err := peer.New(webrtc.Configuration{})
	if err != nil {
		t.Fatalf("Expected remote peer, got: %v", err)
	}
	defer func() { _ = remote.Close() }()

	remoteHandshake := &safetyHandshake{joining: true}
	remote.OnDataChannel(func(dc *webrtc.DataChannel) {
		dc.OnOpen(func() {
			if err := dc.SendText(safetyCodeConfirmedMessage); err != nil {
				fmt.Fprintf(os.Stderr, "send: %v\n", err)
			}
			commit, err := remoteHandshake.start()
			if err != nil {
				fmt.Fprintf(os.Stderr, "start: %v\n", err)
				return
			}
			if err := dc.SendText(commit); err != nil {
				fmt.Fprintf(os.Stderr, "send: %v\n", err)
			}
		})
		dc.OnMessage(func(msg webrtc.DataChannelMessage) {
			text := string(msg.Data)
			if isSafetyHandshakeMessage(text) {
				reveal, err := remoteHandshake.receive(text)
				if err != nil {
					fmt.Fprintf(os.Stderr, "handshake: %v\n", err)
					return
				}
				for _, text := range []string{reveal, safetyCodeConfirmedMessage, "sent before local confirmation"} {
					if err := dc.SendText(text); err != nil {
						fmt.Fprintf(os.Stderr, "send: %v\n", err)
					}
				}
				return
			}
			fmt.Fprintf(os.Stderr, "received %q\n", text)
			if text == "world" {
				if err := dc.SendText(chatReply); err != nil {
					fmt.Fprintf(os.Stderr, "send reply: %v\n", err)
				}
			}
		})
	})

	dc, err := local.CreateDataChannel("chat")
	if err != nil {
		t.Fatalf("Expected data channel, got: %v", err)
	}
	results := make(chan safetyHandshakeResult, 1)
	c := &chat{report: func(result safetyHandshakeResult) { results <- result }}
	c.attach(dc)

	connectTestPeers(t, local, remote)

	select {
	case result := <-results:
		if result.err != nil {
			t.Fatalf("Expected handshake done, got: %v", result.err)
		}
	case <-time.After(helperTimeout):
		t.Fatal("Expected handshake done before timeout")
	}
	fmt.Println("waiting for local confirmation")
	time.Sleep(time.Second)
	if c.isOpen() {
		t.Fatal("Expected chat closed before local confirmation, got: open")
	}
	c.confirmLocal()

	time.Sleep(helperTimeout)
}

func connectTestPeers(t *testing.T, offerer, answerer *peer.Peer) {
	t.Helper()

	offerer.OnICECandidate(func(c webrtc.ICECandidateInit) {
		_ = answerer.AddICECandidate(c)
	})
	answerer.OnICECandidate(func(c webrtc.ICECandidateInit) {
		_ = offerer.AddICECandidate(c)
	})

	offer, err := offerer.CreateOffer()
	if err != nil {
		t.Fatalf("Expected offer, got: %v", err)
	}
	answer, err := answerer.HandleOffer(offer)
	if err != nil {
		t.Fatalf("Expected answer, got: %v", err)
	}
	if err := offerer.HandleAnswer(answer); err != nil {
		t.Fatalf("Expected answer applied, got: %v", err)
	}
}

func helperCommand(t *testing.T, mode string, env ...string) *exec.Cmd {
	t.Helper()

	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperProcess$")
	cmd.Env = append(os.Environ(), append([]string{helperEnv + "=" + mode}, env...)...)
	cmd.Stderr = &bytes.Buffer{}

	return cmd
}

func startHelper(t *testing.T, cmd *exec.Cmd) <-chan string {
	t.Helper()

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("Expected stdout pipe, got: %v", err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("Expected helper process started, got: %v", err)
	}
	t.Cleanup(func() { stopHelper(cmd) })

	lines := make(chan string, 128)
	go func() {
		defer close(lines)
		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			lines <- scanner.Text()
		}
	}()

	return lines
}

func stopHelper(cmd *exec.Cmd) {
	if cmd.ProcessState != nil {
		return
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
}

func waitForLine(t *testing.T, lines <-chan string, want string) []string {
	t.Helper()

	deadline := time.After(helperTimeout)
	var seen []string
	for {
		select {
		case line, ok := <-lines:
			if !ok {
				t.Fatalf("Expected line %q, helper output ended: %q", want, seen)
			}
			if strings.TrimSpace(line) == strings.TrimSpace(want) {
				return seen
			}
			seen = append(seen, line)
		case <-deadline:
			t.Fatalf("Expected line %q before timeout, got: %q", want, seen)
		}
	}
}

func waitForPrefix(t *testing.T, lines <-chan string, prefix string) string {
	t.Helper()

	deadline := time.After(helperTimeout)
	var seen []string
	for {
		select {
		case line, ok := <-lines:
			if !ok {
				t.Fatalf("Expected line starting with %q, helper output ended: %q", prefix, seen)
			}
			if strings.HasPrefix(line, prefix) {
				return line
			}
			seen = append(seen, line)
		case <-deadline:
			t.Fatalf("Expected line starting with %q before timeout, got: %q", prefix, seen)
		}
	}
}
