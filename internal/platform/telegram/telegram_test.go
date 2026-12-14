package telegram_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/MikioNatsu/tensei_v2/internal/platform/telegram"
	"github.com/MikioNatsu/tensei_v2/internal/platform/telegram/telegramtest"
)

func TestErrorsAreClassifiedAndHideTheToken(t *testing.T) {
	fake := telegramtest.New(t)
	c := telegram.New("123:SECRET-TOKEN", fake.URL)
	ctx := context.Background()

	fake.Block(1)
	_, err := c.SendMessage(ctx, telegram.Send{ChatID: 1, Text: "hi"})
	if !telegram.Blocked(err) {
		t.Fatalf("blocked chat: %v", err)
	}
	fake.Throttle(2)
	_, err = c.SendMessage(ctx, telegram.Send{ChatID: 2, Text: "hi"})
	if d, ok := telegram.Throttled(err); !ok || d != 3*time.Second {
		t.Fatalf("throttled: %v %v", d, ok)
	}
	if _, err := c.SendMessage(ctx, telegram.Send{ChatID: 3, Text: "hi", Markup: telegram.Rows(telegram.Row(telegram.Data("a", "b")))}); err != nil {
		t.Fatal(err)
	}
	if got := fake.Calls("sendMessage")[2].Buttons(); len(got) != 1 || got[0] != "a|b" {
		t.Fatalf("buttons = %v", got)
	}

	// A network failure must not leak the token (it is part of the URL).
	dead := telegram.New("123:SECRET-TOKEN", "http://127.0.0.1:1")
	_, err = dead.GetMe(ctx)
	if err == nil || strings.Contains(err.Error(), "SECRET-TOKEN") {
		t.Fatalf("error leaks the token: %v", err)
	}
}
