// Package telegram is a small Telegram Bot API client: the types and methods
// the bot and the notification sender use, nothing more. The base URL is
// configurable so tests can point it at a fake server.
package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

const DefaultBase = "https://api.telegram.org"

// Client calls the Bot API for one bot token.
type Client struct {
	token string
	base  string
	http  *http.Client
}

// New returns a client; base "" means api.telegram.org.
func New(token, base string) *Client {
	if base == "" {
		base = DefaultBase
	}
	return &Client{token: token, base: strings.TrimRight(base, "/"), http: &http.Client{Timeout: 70 * time.Second}}
}

// Error is an unsuccessful Bot API answer.
type Error struct {
	Code        int
	Description string
	RetryAfter  int // seconds, on 429
}

func (e *Error) Error() string { return fmt.Sprintf("telegram: %d %s", e.Code, e.Description) }

// Blocked reports whether the user blocked the bot or deleted their account:
// messages to them will never go through.
func Blocked(err error) bool {
	var e *Error
	if !errors.As(err, &e) || e.Code != http.StatusForbidden {
		return false
	}
	d := strings.ToLower(e.Description)
	return strings.Contains(d, "blocked") || strings.Contains(d, "deactivated") || strings.Contains(d, "chat not found")
}

// Throttled reports a 429 and how long Telegram asked to wait.
func Throttled(err error) (time.Duration, bool) {
	var e *Error
	if !errors.As(err, &e) || e.Code != http.StatusTooManyRequests {
		return 0, false
	}
	return time.Duration(max(e.RetryAfter, 1)) * time.Second, true
}

// NotModified is the harmless error of an edit that changes nothing.
func NotModified(err error) bool {
	var e *Error
	return errors.As(err, &e) && strings.Contains(e.Description, "message is not modified")
}

// Call posts params as JSON to method and decodes the result into out (may be nil).
func (c *Client) Call(ctx context.Context, method string, params, out any) error {
	body, err := json.Marshal(params)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/bot"+c.token+"/"+method, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		// The URL holds the token: never let it reach a log.
		var ue interface{ Unwrap() error }
		if errors.As(err, &ue) {
			return fmt.Errorf("telegram %s: %w", method, ue.Unwrap())
		}
		return fmt.Errorf("telegram %s: request failed", method)
	}
	defer res.Body.Close()
	var env struct {
		OK          bool            `json:"ok"`
		Result      json.RawMessage `json:"result"`
		ErrorCode   int             `json:"error_code"`
		Description string          `json:"description"`
		Parameters  struct {
			RetryAfter int `json:"retry_after"`
		} `json:"parameters"`
	}
	if err := json.NewDecoder(res.Body).Decode(&env); err != nil {
		return fmt.Errorf("telegram %s: bad response (%d)", method, res.StatusCode)
	}
	if !env.OK {
		code := env.ErrorCode
		if code == 0 {
			code = res.StatusCode
		}
		return &Error{Code: code, Description: env.Description, RetryAfter: env.Parameters.RetryAfter}
	}
	if out != nil {
		return json.Unmarshal(env.Result, out)
	}
	return nil
}

// ---- types ----

type User struct {
	ID           int64  `json:"id"`
	IsBot        bool   `json:"is_bot"`
	FirstName    string `json:"first_name"`
	LastName     string `json:"last_name,omitempty"`
	Username     string `json:"username,omitempty"`
	LanguageCode string `json:"language_code,omitempty"`
}

type Chat struct {
	ID   int64  `json:"id"`
	Type string `json:"type"`
}

type Message struct {
	MessageID int64  `json:"message_id"`
	From      *User  `json:"from,omitempty"`
	Chat      Chat   `json:"chat"`
	Date      int64  `json:"date"`
	Text      string `json:"text,omitempty"`
	Caption   string `json:"caption,omitempty"`
	Video     *Video `json:"video,omitempty"`
	// ViaBot is set on messages sent through a bot's inline mode.
	ViaBot *User `json:"via_bot,omitempty"`
}

// Video is a video file Telegram stores; FileID resends it from this bot.
type Video struct {
	FileID   string `json:"file_id"`
	Duration int    `json:"duration"`
}

type CallbackQuery struct {
	ID      string   `json:"id"`
	From    User     `json:"from"`
	Message *Message `json:"message,omitempty"`
	Data    string   `json:"data,omitempty"`
}

type InlineQuery struct {
	ID     string `json:"id"`
	From   User   `json:"from"`
	Query  string `json:"query"`
	Offset string `json:"offset"`
}

type Update struct {
	UpdateID      int64          `json:"update_id"`
	Message       *Message       `json:"message,omitempty"`
	CallbackQuery *CallbackQuery `json:"callback_query,omitempty"`
	InlineQuery   *InlineQuery   `json:"inline_query,omitempty"`
}

// Button is an inline keyboard button: a link (URL) or a callback (Data).
type Button struct {
	Text string `json:"text"`
	URL  string `json:"url,omitempty"`
	Data string `json:"callback_data,omitempty"`
}

// Keyboard is an inline keyboard, row by row.
type Keyboard struct {
	Rows [][]Button `json:"inline_keyboard"`
}

// Link and Data build buttons.
func Link(text, url string) Button  { return Button{Text: text, URL: url} }
func Data(text, data string) Button { return Button{Text: text, Data: data} }

// Rows builds a keyboard with one row per argument.
func Rows(rows ...[]Button) *Keyboard {
	out := make([][]Button, 0, len(rows))
	for _, r := range rows {
		if len(r) > 0 {
			out = append(out, r)
		}
	}
	return &Keyboard{Rows: out}
}

// Row is a helper for one keyboard row.
func Row(b ...Button) []Button { return b }

// ---- methods ----

// GetUpdates long-polls for updates after offset.
func (c *Client) GetUpdates(ctx context.Context, offset int64, timeout int) ([]Update, error) {
	var out []Update
	err := c.Call(ctx, "getUpdates", map[string]any{
		"offset": offset, "timeout": timeout, "allowed_updates": []string{"message", "callback_query", "inline_query"},
	}, &out)
	return out, err
}

// Send is a text message (Telegram HTML), without link previews.
type Send struct {
	ChatID int64
	Text   string
	Markup *Keyboard
}

func (c *Client) SendMessage(ctx context.Context, m Send) (Message, error) {
	params := map[string]any{"chat_id": m.ChatID, "text": m.Text, "parse_mode": "HTML"}
	if m.Markup != nil {
		params["reply_markup"] = m.Markup
	}
	params["link_preview_options"] = map[string]bool{"is_disabled": true}
	var out Message
	err := c.Call(ctx, "sendMessage", params, &out)
	return out, err
}

// EditMessageText replaces a message the bot sent (a menu answering a button).
func (c *Client) EditMessageText(ctx context.Context, chatID, messageID int64, text string, kb *Keyboard) error {
	params := map[string]any{"chat_id": chatID, "message_id": messageID, "text": text, "parse_mode": "HTML",
		"link_preview_options": map[string]bool{"is_disabled": true}}
	if kb != nil {
		params["reply_markup"] = kb
	}
	err := c.Call(ctx, "editMessageText", params, nil)
	if NotModified(err) {
		return nil
	}
	return err
}

// AnswerCallback stops the button's spinner, optionally with a short notice.
func (c *Client) AnswerCallback(ctx context.Context, id, text string, alert bool) error {
	params := map[string]any{"callback_query_id": id}
	if text != "" {
		params["text"] = text
		params["show_alert"] = alert
	}
	return c.Call(ctx, "answerCallbackQuery", params, nil)
}

// SendVideo sends a video Telegram already has (file_id). Protected content
// cannot be forwarded or saved.
func (c *Client) SendVideo(ctx context.Context, chatID int64, fileID, caption string, kb *Keyboard) (Message, error) {
	params := map[string]any{"chat_id": chatID, "video": fileID, "caption": caption, "parse_mode": "HTML",
		"protect_content": true, "supports_streaming": true}
	if kb != nil {
		params["reply_markup"] = kb
	}
	var out Message
	err := c.Call(ctx, "sendVideo", params, &out)
	return out, err
}

// SendPhoto sends a picture by URL with a caption.
func (c *Client) SendPhoto(ctx context.Context, chatID int64, url, caption string, kb *Keyboard) (Message, error) {
	params := map[string]any{"chat_id": chatID, "photo": url, "caption": caption, "parse_mode": "HTML"}
	if kb != nil {
		params["reply_markup"] = kb
	}
	var out Message
	err := c.Call(ctx, "sendPhoto", params, &out)
	return out, err
}

// InlineArticle is one result of inline mode.
type InlineArticle struct {
	Type        string         `json:"type"` // "article"
	ID          string         `json:"id"`
	Title       string         `json:"title"`
	Description string         `json:"description,omitempty"`
	ThumbURL    string         `json:"thumbnail_url,omitempty"`
	Content     map[string]any `json:"input_message_content"`
	Markup      *Keyboard      `json:"reply_markup,omitempty"`
}

func (c *Client) AnswerInline(ctx context.Context, id string, results []InlineArticle, cacheSeconds int) error {
	return c.Call(ctx, "answerInlineQuery", map[string]any{
		"inline_query_id": id, "results": results, "cache_time": cacheSeconds, "is_personal": false,
	}, nil)
}

// Command is an entry of the bot's / menu.
type Command struct {
	Command     string `json:"command"`
	Description string `json:"description"`
}

// SetCommands sets the / menu for one language ("" = default).
func (c *Client) SetCommands(ctx context.Context, cmds []Command, lang string) error {
	params := map[string]any{"commands": cmds}
	if lang != "" {
		params["language_code"] = lang
	}
	return c.Call(ctx, "setMyCommands", params, nil)
}

// GetMe checks the token and returns the bot's own account.
func (c *Client) GetMe(ctx context.Context) (User, error) {
	var out User
	err := c.Call(ctx, "getMe", map[string]any{}, &out)
	return out, err
}
