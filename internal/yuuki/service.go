// Package yuuki backs the Yuuki Café chat. The API checks who may ask and how
// often (yuuki.rules, by tier, per Tashkent day), keeps the conversation and
// asks ai_service for the answer. ai_service only ever sees the question, a
// few earlier messages, the user's open quests (for hints) and their first
// name; it never gets ids or contact details.
package yuuki

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/MikioNatsu/tensei_v2/internal/economy"
	"github.com/MikioNatsu/tensei_v2/internal/platform/db"
	"github.com/MikioNatsu/tensei_v2/internal/platform/tz"
	"github.com/MikioNatsu/tensei_v2/internal/progress"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

var (
	ErrOff     = errors.New("yuuki: chat is off")
	ErrBusy    = errors.New("yuuki: ai_service did not answer")
	ErrLimit   = errors.New("yuuki: daily limit reached")
	ErrBadBody = errors.New("yuuki: empty or too long")
)

// Limited carries the number behind ErrLimit or ErrBadBody.
type Limited struct {
	Err   error
	Limit int
}

func (e *Limited) Error() string { return fmt.Sprintf("%v (limit %d)", e.Err, e.Limit) }
func (e *Limited) Unwrap() error { return e.Err }

// pageSize is how many messages the café page loads at once.
const pageSize = 30

type Service struct {
	pool     *pgxpool.Pool
	q        *store.Queries
	settings *economy.Settings
	game     *progress.Service
	log      *slog.Logger
	now      func() time.Time

	url    string
	key    string
	client *http.Client
}

type Options struct {
	Pool     *pgxpool.Pool
	Settings *economy.Settings
	Game     *progress.Service
	Log      *slog.Logger
	Now      func() time.Time

	// URL of ai_service; empty turns the chat off.
	URL     string
	Key     string
	Timeout time.Duration
	Client  *http.Client // tests
}

func NewService(o Options) *Service {
	s := &Service{
		pool: o.Pool, q: store.New(o.Pool), settings: o.Settings, game: o.Game, log: o.Log, now: o.Now,
		url: strings.TrimRight(o.URL, "/"), key: o.Key, client: o.Client,
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.client == nil {
		t := o.Timeout
		if t <= 0 {
			t = 60 * time.Second
		}
		s.client = &http.Client{Timeout: t}
	}
	return s
}

// Enabled reports whether ai_service is configured.
func (s *Service) Enabled() bool { return s.url != "" }

// Message is one line of the chat.
type Message struct {
	ID        int64     `json:"id"`
	Role      string    `json:"role"` // user | assistant
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

// State is GET /yuuki.
type State struct {
	Enabled   bool      `json:"enabled"`
	Used      int       `json:"used"`  // questions asked today
	Limit     int       `json:"limit"` // questions allowed today
	MaxLength int       `json:"max_length"`
	ResetsAt  time.Time `json:"resets_at"`
	Messages  []Message `json:"messages"` // oldest first
	More      bool      `json:"more"`     // older messages exist
}

func (s *Service) limit(ctx context.Context, q store.Querier, cfg economy.Config, userID int64, now time.Time) (int, error) {
	st, err := economy.UserStatus(ctx, q, userID, now)
	if err != nil {
		return 0, err
	}
	return cfg.Yuuki.Daily[st.Tier], nil
}

// State returns the newest messages (or those before an id) and today's count.
func (s *Service) State(ctx context.Context, userID int64, before *int64) (State, error) {
	cfg, now := s.settings.Get(ctx), s.now()
	limit, err := s.limit(ctx, s.q, cfg, userID, now)
	if err != nil {
		return State{}, err
	}
	used, err := s.q.CountYuukiQuestionsSince(ctx, store.CountYuukiQuestionsSinceParams{UserID: userID, Since: tz.StartOfDay(now)})
	if err != nil {
		return State{}, err
	}
	rows, err := s.q.ListYuukiMessages(ctx, store.ListYuukiMessagesParams{UserID: userID, Before: before, Lim: pageSize + 1})
	if err != nil {
		return State{}, err
	}
	more := len(rows) > pageSize
	if more {
		rows = rows[:pageSize]
	}
	msgs := make([]Message, 0, len(rows))
	for i := len(rows) - 1; i >= 0; i-- {
		r := rows[i]
		msgs = append(msgs, Message{ID: r.ID, Role: r.Role, Body: r.Body, CreatedAt: r.CreatedAt})
	}
	return State{
		Enabled: s.Enabled(), Used: int(used), Limit: limit, MaxLength: cfg.Yuuki.MaxLength,
		ResetsAt: tz.StartOfDay(now).AddDate(0, 0, 1), Messages: msgs, More: more,
	}, nil
}

// Reply is POST /yuuki/chat.
type Reply struct {
	Question Message          `json:"question"`
	Answer   Message          `json:"answer"`
	Used     int              `json:"used"`
	Limit    int              `json:"limit"`
	Rewards  progress.Rewards `json:"rewards"`
}

// Ask sends one question. The question counts against the daily limit only
// when Yuuki answers.
func (s *Service) Ask(ctx context.Context, userID int64, text, lang string) (Reply, error) {
	if !s.Enabled() {
		return Reply{}, ErrOff
	}
	cfg, now := s.settings.Get(ctx), s.now()
	text = strings.TrimSpace(text)
	if text == "" || utf8.RuneCountInString(text) > cfg.Yuuki.MaxLength {
		return Reply{}, &Limited{Err: ErrBadBody, Limit: cfg.Yuuki.MaxLength}
	}
	if lang != "ru" {
		lang = "uz"
	}

	// Count and record the question under a per-user lock, so parallel sends
	// can't pass the limit.
	var (
		question store.InsertYuukiMessageRow
		limit    int
		used     int64
		history  []store.ListYuukiMessagesRow
		name     string
	)
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.LockYuukiUser(ctx, userID); err != nil {
			return err
		}
		var err error
		if limit, err = s.limit(ctx, q, cfg, userID, now); err != nil {
			return err
		}
		if used, err = q.CountYuukiQuestionsSince(ctx, store.CountYuukiQuestionsSinceParams{UserID: userID, Since: tz.StartOfDay(now)}); err != nil {
			return err
		}
		if used >= int64(limit) {
			return &Limited{Err: ErrLimit, Limit: limit}
		}
		if cfg.Yuuki.History > 0 {
			if history, err = q.ListYuukiMessages(ctx, store.ListYuukiMessagesParams{UserID: userID, Lim: int32(cfg.Yuuki.History)}); err != nil {
				return err
			}
		}
		u, err := q.GetUser(ctx, userID)
		if err != nil {
			return err
		}
		name = u.FirstName
		question, err = q.InsertYuukiMessage(ctx, store.InsertYuukiMessageParams{UserID: userID, Role: "user", Body: text})
		return err
	})
	if err != nil {
		return Reply{}, err
	}

	answer, via, err := s.call(ctx, userID, lang, name, history, text)
	if err != nil {
		// The question doesn't count when Yuuki couldn't answer.
		if derr := s.q.DeleteYuukiMessage(context.WithoutCancel(ctx), store.DeleteYuukiMessageParams{ID: question.ID, UserID: userID}); derr != nil {
			s.log.Error("yuuki: drop unanswered question", "err", derr)
		}
		return Reply{}, err
	}

	var out Reply
	err = db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		a, err := q.InsertYuukiMessage(ctx, store.InsertYuukiMessageParams{UserID: userID, Role: "assistant", Body: answer, Via: via})
		if err != nil {
			return err
		}
		quests, err := s.game.Track(ctx, q, userID, "talk_yuuki", 1)
		if err != nil {
			return err
		}
		out = Reply{
			Question: Message{ID: question.ID, Role: question.Role, Body: question.Body, CreatedAt: question.CreatedAt},
			Answer:   Message{ID: a.ID, Role: a.Role, Body: a.Body, CreatedAt: a.CreatedAt},
			Used:     int(used) + 1, Limit: limit,
			Rewards: progress.Rewards{Quests: quests},
		}
		return nil
	})
	return out, err
}

// Clear deletes the user's chat. Today's questions stay behind as empty,
// hidden rows, so clearing doesn't reset the daily limit.
func (s *Service) Clear(ctx context.Context, userID int64) error {
	return db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.ClearYuukiMessages(ctx, store.ClearYuukiMessagesParams{UserID: userID, Today: tz.StartOfDay(s.now())}); err != nil {
			return err
		}
		return q.HideYuukiQuestions(ctx, userID)
	})
}

// Purge deletes chats older than yuuki.rules.keep_days. The worker runs it daily.
func (s *Service) Purge(ctx context.Context) (int64, error) {
	cfg := s.settings.Get(ctx)
	return s.q.PurgeYuukiMessages(ctx, s.now().AddDate(0, 0, -cfg.Yuuki.KeepDays))
}

// ---------------------------------------------------------------- ai_service

type turn struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type questHint struct {
	Title    string `json:"title"`
	Progress int32  `json:"progress"`
	Goal     int32  `json:"goal"`
}

type chatRequest struct {
	Lang     string      `json:"lang"`
	Name     string      `json:"name"`
	Messages []turn      `json:"messages"`
	Quests   []questHint `json:"quests"`
}

type chatResponse struct {
	Reply string `json:"reply"`
	Via   string `json:"via"`
}

// openQuests lists the quests the user can still finish, for Yuuki's hints.
func (s *Service) openQuests(ctx context.Context, userID int64, lang string) []questHint {
	b, err := s.game.Quests(ctx, userID)
	if err != nil {
		s.log.Warn("yuuki: quests for hints", "err", err)
		return []questHint{} // sent as [], never null
	}
	all := slices.Concat(b.Daily, b.Weekly)
	if b.Chain != nil {
		all = append(all, *b.Chain)
	}
	out := []questHint{}
	for _, q := range all {
		if q.Done {
			continue
		}
		title := q.TitleUz
		if lang == "ru" && q.TitleRu != "" {
			title = q.TitleRu
		}
		out = append(out, questHint{Title: title, Progress: q.Progress, Goal: q.Goal})
	}
	return out
}

func (s *Service) call(ctx context.Context, userID int64, lang, name string, history []store.ListYuukiMessagesRow, text string) (string, string, error) {
	req := chatRequest{Lang: lang, Name: name, Quests: s.openQuests(ctx, userID, lang)}
	for i := len(history) - 1; i >= 0; i-- {
		req.Messages = append(req.Messages, turn{Role: history[i].Role, Content: history[i].Body})
	}
	req.Messages = append(req.Messages, turn{Role: "user", Content: text})

	body, err := json.Marshal(req)
	if err != nil {
		return "", "", err
	}
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, s.url+"/yuuki/chat", bytes.NewReader(body))
	if err != nil {
		return "", "", err
	}
	hr.Header.Set("Content-Type", "application/json")
	if s.key != "" {
		hr.Header.Set("X-Internal-Key", s.key)
	}
	res, err := s.client.Do(hr)
	if err != nil {
		s.log.Warn("yuuki: ai_service", "err", err)
		return "", "", ErrBusy
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if res.StatusCode != http.StatusOK {
		s.log.Warn("yuuki: ai_service status", "status", res.StatusCode, "body", truncate(string(raw), 200))
		return "", "", ErrBusy
	}
	var out chatResponse
	if err := json.Unmarshal(raw, &out); err != nil || strings.TrimSpace(out.Reply) == "" {
		s.log.Warn("yuuki: ai_service reply", "err", err)
		return "", "", ErrBusy
	}
	reply := strings.TrimSpace(out.Reply)
	if utf8.RuneCountInString(reply) > 4000 {
		reply = string([]rune(reply)[:4000])
	}
	return reply, out.Via, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
