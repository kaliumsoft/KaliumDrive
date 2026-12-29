package client

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/websocket"
)

// pushMessage is one message received from the server's push WebSocket.
type pushMessage struct {
	Type   string `json:"type"`
	FileID int64  `json:"fileId,omitempty"`
	Path   string `json:"path,omitempty"`
}

// PushClient maintains a WebSocket connection to the server's push endpoint.
// When the server reports file changes, the client signals the sync loop.
type PushClient struct {
	mu       sync.Mutex
	conn     *websocket.Conn
	wsURL    string
	account  Account
	password []byte
	onChange func() // called when the server reports file changes
	done     chan struct{}
	running  bool
}

// NewPushClient creates a push client for the given account.
func NewPushClient(a Account, pwd []byte, onChange func()) *PushClient {
	return &PushClient{
		account:  a,
		password: pwd,
		onChange: onChange,
		done:     make(chan struct{}),
	}
}

// Start connects to the push WebSocket and runs until Stop is called or the context is cancelled.
func (p *PushClient) Start(ctx context.Context) error {
	p.mu.Lock()
	if p.running {
		p.mu.Unlock()
		return errors.New("push client already running")
	}
	p.running = true
	p.mu.Unlock()

	defer func() {
		p.mu.Lock()
		p.running = false
		p.mu.Unlock()
		close(p.done)
	}()

	wsURL, err := p.discoverWSURL(ctx)
	if err != nil {
		return fmt.Errorf("push: discover WebSocket URL: %w", err)
	}
	p.wsURL = wsURL

	config, err := websocket.NewConfig(wsURL, "https://"+p.account.Server)
	if err != nil {
		return fmt.Errorf("push: websocket config: %w", err)
	}
	config.Header = http.Header{}
	config.Header.Set("Authorization", "Basic "+basicAuth(p.account.Username, string(p.password)))

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-p.done:
			return nil
		default:
		}

		conn, err := websocket.DialConfig(config)
		if err != nil {
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(5 * time.Second):
			}
			continue
		}

		p.mu.Lock()
		p.conn = conn
		p.mu.Unlock()

		for {
			select {
			case <-ctx.Done():
				conn.Close()
				return nil
			case <-p.done:
				conn.Close()
				return nil
			default:
			}

			var msg string
			if err := websocket.Message.Receive(conn, &msg); err != nil {
				break // connection lost, reconnect
			}
			var pm pushMessage
			if jsonErr := json.Unmarshal([]byte(msg), &pm); jsonErr != nil {
				continue
			}
			if pm.Type == "NotifyFile" || pm.Type == "NotifyFileId" {
				if p.onChange != nil {
					p.onChange()
				}
			}
		}
	}
}

// Stop closes the WebSocket connection.
func (p *PushClient) Stop() {
	p.mu.Lock()
	if p.conn != nil {
		p.conn.Close()
		p.conn = nil
	}
	p.running = false
	p.mu.Unlock()
	close(p.done)
}

// basicAuth returns the base64-encoded "user:pass" for HTTP Basic auth.
func basicAuth(user, password string) string {
	return base64.StdEncoding.EncodeToString([]byte(user + ":" + password))
}

// pushClients holds one push client per account.
var pushClients sync.Map

// StartPush starts push notifications for the account if not already running.
func StartPush(ctx context.Context, a Account, pwd []byte, onChange func()) {
	pc := NewPushClient(a, pwd, onChange)
	pushClients.Store(a.ID, pc)
	go func() {
		_ = pc.Start(ctx)
	}()
}

// StopPush stops push notifications for the account.
func StopPush(accountID string) {
	if v, ok := pushClients.Load(accountID); ok {
		if c, ok := v.(*PushClient); ok {
			c.Stop()
		}
		pushClients.Delete(accountID)
	}
}

// StopAllPush stops all push clients.
func StopAllPush() {
	pushClients.Range(func(key, value any) bool {
		if c, ok := value.(*PushClient); ok {
			c.Stop()
		}
		return true
	})
}

func (p *PushClient) isRunning() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.running
}

// discoverWSURL constructs a WebSocket URL from the server address.
func (p *PushClient) discoverWSURL(ctx context.Context) (string, error) {
	_ = ctx
	scheme := "ws"
	if strings.HasPrefix(p.account.Server, "https") {
		scheme = "wss"
	}
	return scheme + "://" + strings.TrimPrefix(p.account.Server, "https://") + "/apps/files_primitivio/websocket", nil
}
