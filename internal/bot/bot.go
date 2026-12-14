// Package bot is the Telegram bot: website login confirmation, watching
// episodes in Telegram, the profile card with the daily reward, payments,
// search and inline sharing, notification settings, and a few staff
// commands. It runs as its own process (cmd/bot) and long-polls Telegram;
// notifications are produced and delivered by the worker (Notifier).
package bot

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/MikioNatsu/tensei_v2/internal/economy"
	"github.com/MikioNatsu/tensei_v2/internal/identity"
	"github.com/MikioNatsu/tensei_v2/internal/payments"
	"github.com/MikioNatsu/tensei_v2/internal/platform/auth"
	"github.com/MikioNatsu/tensei_v2/internal/platform/telegram"
	"github.com/MikioNatsu/tensei_v2/internal/playback"
	"github.com/MikioNatsu/tensei_v2/internal/progress"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

const (
	// pollSeconds is the getUpdates long-poll timeout.
	pollSeconds = 50
	// parallel is how many updates are handled at once.
	parallel = 16
	// handleTimeout bounds one update.
	handleTimeout = 30 * time.Second
)

type Bot struct {
	pool     *pgxpool.Pool
	q        *store.Queries
	settings *economy.Settings
	tg       *telegram.Client
	ident    *identity.Service
	play     *playback.Service
	game     *progress.Service
	pay      *payments.Service
	site     Site
	username string
	log      *slog.Logger
	now      func() time.Time
}

type Options struct {
	Pool     *pgxpool.Pool
	Settings *economy.Settings
	TG       *telegram.Client
	Identity *identity.Service
	Play     *playback.Service
	Game     *progress.Service
	Pay      *payments.Service
	SiteURL  string
	Username string // the bot's @username, for links
	Log      *slog.Logger
	Now      func() time.Time // tests
}

func New(o Options) *Bot {
	now := o.Now
	if now == nil {
		now = time.Now
	}
	return &Bot{pool: o.Pool, q: store.New(o.Pool), settings: o.Settings, tg: o.TG, ident: o.Identity,
		play: o.Play, game: o.Game, pay: o.Pay, site: NewSite(o.SiteURL), username: o.Username, log: o.Log, now: now}
}

// Commands is the / menu, per language.
func Commands(l Lang) []telegram.Command {
	if l == RU {
		return []telegram.Command{
			{Command: "me", Description: "Профиль, энергия, награда дня"},
			{Command: "pay", Description: "Кристаллы и подписка"},
			{Command: "notify", Description: "Уведомления"},
			{Command: "lang", Description: "Язык: Oʻzbekcha / Русский"},
			{Command: "help", Description: "Что умеет бот"},
		}
	}
	return []telegram.Command{
		{Command: "me", Description: "Profil, energiya, kunlik sovgʻa"},
		{Command: "pay", Description: "Kristallar va obuna"},
		{Command: "notify", Description: "Xabarlar"},
		{Command: "lang", Description: "Til: Oʻzbekcha / Русский"},
		{Command: "help", Description: "Bot nima qila oladi"},
	}
}

// SetCommands publishes the / menu in both languages.
func (b *Bot) SetCommands(ctx context.Context) error {
	if err := b.tg.SetCommands(ctx, Commands(UZ), ""); err != nil {
		return err
	}
	return b.tg.SetCommands(ctx, Commands(RU), "ru")
}

// Run long-polls Telegram until ctx ends. Only one process may poll a bot.
func (b *Bot) Run(ctx context.Context) error {
	var offset int64
	sem := make(chan struct{}, parallel)
	var wg sync.WaitGroup
	defer wg.Wait()
	for ctx.Err() == nil {
		ups, err := b.tg.GetUpdates(ctx, offset, pollSeconds)
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			wait := 3 * time.Second
			if d, ok := telegram.Throttled(err); ok {
				wait = d
			}
			b.log.Warn("getUpdates failed", "err", err, "retry_in", wait)
			select {
			case <-ctx.Done():
			case <-time.After(wait):
			}
			continue
		}
		for _, u := range ups {
			offset = u.UpdateID + 1
			sem <- struct{}{}
			wg.Add(1)
			go func(u telegram.Update) {
				defer func() { <-sem; wg.Done() }()
				// A shutdown lets updates already taken finish.
				hctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), handleTimeout)
				defer cancel()
				b.Handle(hctx, u)
			}(u)
		}
	}
	return nil
}

// Handle processes one update. Errors are logged, and the user is told when
// something failed on our side.
func (b *Bot) Handle(ctx context.Context, u telegram.Update) {
	defer func() {
		if r := recover(); r != nil {
			b.log.Error("bot panic", "panic", r, "stack", string(debug.Stack()))
		}
	}()
	switch {
	case u.Message != nil:
		b.onMessage(ctx, u.Message)
	case u.CallbackQuery != nil:
		b.onCallback(ctx, u.CallbackQuery)
	case u.InlineQuery != nil:
		b.onInline(ctx, u.InlineQuery)
	}
}

// chat is one conversation turn: who is talking and where replies go.
type chat struct {
	user store.User
	lang Lang
	id   int64 // chat id
	// For button presses: the message the button is on, edited in place.
	msgID int64
}

func tgUser(f *telegram.User) *auth.TelegramUser {
	return &auth.TelegramUser{ID: f.ID, Username: f.Username, FirstName: f.FirstName, LastName: f.LastName}
}

// register signs up or refreshes the Telegram user (as /start does): the
// account, its wallet and the signup bonus, exactly like a first website login.
func (b *Bot) register(ctx context.Context, f *telegram.User, ref string) (store.User, error) {
	res, err := b.ident.LoginTelegram(ctx, tgUser(f), "", ref)
	if err != nil {
		return store.User{}, err
	}
	u := res.User
	if res.Created {
		u.Lang = string(LangOf(f.LanguageCode))
		if err := b.q.SetUserLang(ctx, store.SetUserLangParams{ID: u.ID, Lang: u.Lang}); err != nil {
			return store.User{}, err
		}
	}
	return u, nil
}

// whoIs loads the user behind a Telegram account, registering them on first
// contact, and records that they talk to the bot.
func (b *Bot) whoIs(ctx context.Context, f *telegram.User, ref string, refresh bool) (store.User, error) {
	u, err := b.q.GetUserByTgID(ctx, f.ID)
	switch {
	case errors.Is(err, pgx.ErrNoRows) || (err == nil && refresh):
		u, err = b.register(ctx, f, ref)
		if err != nil {
			return store.User{}, err
		}
	case err != nil:
		return store.User{}, err
	case u.BannedAt != nil:
		return store.User{}, identity.ErrBanned
	}
	if u.BotStartedAt == nil || u.BotBlockedAt != nil || refresh {
		if err := b.q.MarkBotStarted(ctx, u.ID); err != nil {
			return store.User{}, err
		}
	}
	return u, nil
}

// reply sends text to the chat.
func (b *Bot) reply(ctx context.Context, c chat, text string, kb *telegram.Keyboard) {
	if _, err := b.tg.SendMessage(ctx, telegram.Send{ChatID: c.id, Text: text, Markup: kb}); err != nil {
		b.sendFailed(ctx, c, err)
	}
}

// show replaces the message a button was pressed on, or sends a new one.
func (b *Bot) show(ctx context.Context, c chat, text string, kb *telegram.Keyboard) {
	if c.msgID == 0 {
		b.reply(ctx, c, text, kb)
		return
	}
	if err := b.tg.EditMessageText(ctx, c.id, c.msgID, text, kb); err != nil {
		// The message may be a video or too old to edit: send a new one.
		b.reply(ctx, c, text, kb)
	}
}

func (b *Bot) sendFailed(ctx context.Context, c chat, err error) {
	if telegram.Blocked(err) && c.user.ID != 0 {
		if err := b.q.MarkBotBlocked(ctx, c.user.ID); err != nil {
			b.log.Error("mark bot blocked", "user", c.user.ID, "err", err)
		}
		return
	}
	b.log.Warn("bot send failed", "err", err)
}

func (b *Bot) fail(ctx context.Context, c chat, where string, err error) {
	b.log.Error("bot "+where, "user", c.user.ID, "err", err)
	b.reply(ctx, c, T(c.lang, "error"), nil)
}

func (b *Bot) onMessage(ctx context.Context, m *telegram.Message) {
	if m.From == nil || m.From.IsBot || m.Chat.Type != "private" || m.ViaBot != nil {
		return
	}
	text := strings.TrimSpace(m.Text)
	if m.Video != nil {
		text = strings.TrimSpace(m.Caption)
	}
	cmd, arg := splitCommand(text)
	if text != "" && !strings.HasPrefix(text, "/") {
		cmd, arg = "", text
	}
	c := chat{id: m.Chat.ID, lang: LangOf(m.From.LanguageCode)}

	var ref, payload string
	if cmd == "start" {
		payload = arg
		ref = strings.TrimPrefix(payload, "ref_")
		if ref == payload || !progress.ValidRefCode(ref) {
			ref = ""
		}
		// A login link carries the referral code of the browser that asked.
		if code, ok := strings.CutPrefix(payload, identity.BotLoginPrefix); ok {
			if req, err := b.ident.BotLoginByCode(ctx, code); err == nil && progress.ValidRefCode(req.Ref) {
				ref = req.Ref
			}
		}
	}
	u, err := b.whoIs(ctx, m.From, ref, cmd == "start")
	if errors.Is(err, identity.ErrBanned) {
		b.reply(ctx, c, T(c.lang, "banned"), nil)
		return
	}
	if err != nil {
		b.fail(ctx, c, "user", err)
		return
	}
	c.user, c.lang = u, LangOf(u.Lang)

	switch cmd {
	case "start":
		b.start(ctx, c, m.From, payload)
	case "me", "profile":
		b.profile(ctx, c)
	case "pay", "premium":
		b.payMenu(ctx, c)
	case "notify":
		b.notifyMenu(ctx, c)
	case "lang":
		b.langMenu(ctx, c)
	case "help":
		b.reply(ctx, c, T(c.lang, "help", b.username), nil)
	case "search":
		b.search(ctx, c, arg)
	case "stats":
		b.stats(ctx, c)
	case "setvideo":
		b.setVideo(ctx, c, m, arg)
	case "":
		if arg == "" {
			return // a sticker, a photo...
		}
		b.search(ctx, c, arg)
	default:
		b.reply(ctx, c, T(c.lang, "help", b.username), nil)
	}
}

// splitCommand splits "/cmd@bot arg" into "cmd" and "arg".
func splitCommand(text string) (string, string) {
	if !strings.HasPrefix(text, "/") {
		return "", ""
	}
	head, arg, _ := strings.Cut(text[1:], " ")
	head, _, _ = strings.Cut(head, "@")
	return strings.ToLower(head), strings.TrimSpace(arg)
}

// prefs reads users.notify.
func prefs(raw []byte) map[string]bool {
	m := map[string]bool{}
	_ = json.Unmarshal(raw, &m)
	return m
}

// role re-reads the user's role from the database.
func (b *Bot) role(ctx context.Context, userID int64) auth.Role {
	r, err := b.q.GetUserRole(ctx, userID)
	if err != nil || !r.Active {
		return auth.RoleUser
	}
	return auth.Role(r.Role)
}
