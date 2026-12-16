package client

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/pion/webrtc/v5"
)

// The only stdin reader in the program.
var stdinLines = sync.OnceValue(func() <-chan stdinLine {
	return readLines(os.Stdin)
})

type stdinLine struct {
	text   string
	readAt time.Time
}

func readLines(r io.Reader) <-chan stdinLine {
	lines := make(chan stdinLine)
	go func() {
		defer close(lines)
		reader := bufio.NewReader(r)
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				return
			}
			lines <- stdinLine{text: line, readAt: time.Now()}
		}
	}()
	return lines
}

const safetyCodeConfirmedMessage = "lightrdp:safety-code-confirmed"

type chat struct {
	mu              sync.Mutex
	channel         *webrtc.DataChannel
	channelOpen     bool
	handshake       safetyHandshake
	handshakeFailed bool
	report          func(safetyHandshakeResult)
	opened          func(*chat)
	closed          func(*chat)
	localConfirmed  bool
	remoteConfirmed bool
	open            bool
	expired         bool
	openedAt        time.Time
}

func (c *chat) attach(dc *webrtc.DataChannel) {
	c.mu.Lock()
	c.channel = dc
	c.mu.Unlock()

	dc.OnOpen(c.onChannelOpen)
	dc.OnMessage(c.onMessage)
	dc.OnClose(c.onChannelClose)
}

func (c *chat) onChannelClose() {
	if c.closed != nil {
		c.closed(c)
	}
}

func (c *chat) closeChannel() {
	c.mu.Lock()
	channel := c.channel
	c.mu.Unlock()
	if channel != nil {
		_ = channel.Close()
	}
}

func (c *chat) onChannelOpen() {
	result, opened := c.openChannel()
	if opened {
		c.notifyOpened()
	}
	if result != nil {
		c.report(*result)
	}
}

func (c *chat) openChannel() (*safetyHandshakeResult, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.channelOpen = true
	if c.localConfirmed {
		c.sendConfirmation()
	}
	opened := c.openIfReady()

	if !c.handshake.joining {
		return nil, opened
	}
	message, err := c.handshake.start()
	if err == nil {
		err = c.channel.SendText(message)
	}
	if err != nil {
		return c.failHandshake(err), opened
	}
	return nil, opened
}

func (c *chat) notifyOpened() {
	if c.opened != nil {
		c.opened(c)
	}
}

func (c *chat) failHandshake(err error) *safetyHandshakeResult {
	c.handshakeFailed = true
	return &safetyHandshakeResult{chat: c, err: err}
}

// confirmLocal reports whether this confirmation opened the chat.
func (c *chat) confirmLocal() bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.localConfirmed {
		return false
	}
	c.localConfirmed = true
	if c.channelOpen {
		c.sendConfirmation()
	}
	return c.openIfReady()
}

// expire stops the chat from opening later, and reports false if it is
// already open.
func (c *chat) expire() bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.open {
		return false
	}
	c.expired = true
	return true
}

func (c *chat) isOpen() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.open
}

func (c *chat) onMessage(msg webrtc.DataChannelMessage) {
	result, handled := c.receiveHandshake(msg)
	if result != nil {
		c.report(*result)
	}
	if handled {
		return
	}

	if c.receiveText(msg) {
		c.notifyOpened()
	}
}

func (c *chat) receiveText(msg webrtc.DataChannelMessage) bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.remoteConfirmed {
		if c.handshake.done && msg.IsString && string(msg.Data) == safetyCodeConfirmedMessage {
			c.remoteConfirmed = true
			return c.openIfReady()
		}
		return false
	}
	if c.open {
		fmt.Printf("< %s\n", sanitize(string(msg.Data)))
	}
	return false
}

func (c *chat) receiveHandshake(msg webrtc.DataChannelMessage) (*safetyHandshakeResult, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.handshakeFailed {
		return nil, true
	}
	text := string(msg.Data)
	if c.open || !msg.IsString || !isSafetyHandshakeMessage(text) {
		return nil, false
	}

	reply, err := c.handshake.receive(text)
	if err == nil && reply != "" {
		err = c.channel.SendText(reply)
	}
	if err != nil {
		return c.failHandshake(err), true
	}
	if !c.handshake.done {
		return nil, true
	}
	joinerNonce, hostNonce := c.handshake.nonces()
	return &safetyHandshakeResult{chat: c, joinerNonce: joinerNonce, hostNonce: hostNonce}, true
}

func (c *chat) sendConfirmation() {
	if err := c.channel.SendText(safetyCodeConfirmedMessage); err != nil {
		fmt.Println("failed to send:", err)
	}
}

func (c *chat) openIfReady() bool {
	if c.open || c.expired || !c.handshake.done || !c.channelOpen || !c.localConfirmed || !c.remoteConfirmed {
		return false
	}
	c.open = true
	c.openedAt = time.Now()

	fmt.Printf("\n DataChannel '%s' open! Type messages: \n", sanitize(c.channel.Label()))
	go c.forwardInput(c.channel, c.openedAt)
	return true
}

func (c *chat) forwardInput(dc *webrtc.DataChannel, openedAt time.Time) {
	for line := range stdinLines() {
		if line.readAt.Before(openedAt) {
			continue
		}
		if text := strings.TrimSpace(line.text); text != "" {
			if err := dc.SendText(text); err != nil {
				fmt.Println("failed to send:", err)
			}
		}
	}
}

// sanitize removes control characters (ANSI escape sequences, \r...)
// and bidirectional characters, so the other side cannot manipulate the terminal.
func sanitize(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\t':
			return r
		case unicode.IsControl(r),
			r >= 0x202A && r <= 0x202E,
			r >= 0x2066 && r <= 0x2069:
			return -1
		}
		return r
	}, s)
}
