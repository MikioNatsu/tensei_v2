package bot

import (
	"fmt"
	"html"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/MikioNatsu/tensei_v2/internal/platform/tz"
)

// Lang is a message language: "uz" (default) or "ru".
type Lang string

const (
	UZ Lang = "uz"
	RU Lang = "ru"
)

// LangOf maps a stored language or a Telegram language_code to a Lang.
func LangOf(code string) Lang {
	if strings.HasPrefix(strings.ToLower(code), "ru") {
		return RU
	}
	return UZ
}

// texts holds every message, Uzbek then Russian. Both strings of a key take
// the same fmt arguments in the same order.
var texts = map[string][2]string{
	"welcome": {
		"Salom, %s! Men Tensei botiman.\n\nAnime nomini yozing — topib beraman. Qismlarni shu yerda koʻrish, kunlik sovgʻani olish va obunani toʻlash mumkin.",
		"Привет, %s! Я бот Tensei.\n\nНапишите название аниме — я найду. Здесь можно смотреть серии, забирать ежедневную награду и оплачивать подписку.",
	},
	"help": {
		"Anime nomini yozing — qidiraman.\n\n/me — profil va energiya\n/pay — kristallar va obuna\n/notify — xabarlar\n/lang — til\n\nBoshqa chatda: @%s va anime nomi — doʻstga ulashish.",
		"Напишите название аниме — я поищу.\n\n/me — профиль и энергия\n/pay — кристаллы и подписка\n/notify — уведомления\n/lang — язык\n\nВ любом чате: @%s и название — чтобы поделиться с другом.",
	},
	"banned":        {"Hisobingiz bloklangan.", "Ваш аккаунт заблокирован."},
	"error":         {"Nimadir ishlamadi. Birozdan keyin yana urinib koʻring.", "Что-то пошло не так. Попробуйте чуть позже."},
	"search_prompt": {"Anime nomini yozing.", "Напишите название аниме."},
	"search_none":   {"«%s» boʻyicha hech narsa topilmadi. Boshqa nom bilan urinib koʻring.", "По запросу «%s» ничего не найдено. Попробуйте другое название."},
	"search_found":  {"«%s» boʻyicha topildi:", "Нашлось по запросу «%s»:"},
	"gone":          {"Bu anime endi mavjud emas.", "Этого аниме больше нет."},
	"no_episodes":   {"Hali qismlar yoʻq.", "Серий пока нет."},
	"choose_ep":     {"Qismni tanlang:", "Выберите серию:"},
	"eps_count":     {"%d ta qism", "серий: %d"},
	"open_site":     {"🌐 Saytda ochish", "🌐 Открыть на сайте"},
	"back":          {"◀ Orqaga", "◀ Назад"},
	"prev":          {"◀", "◀"},
	"next":          {"▶", "▶"},
	"watch":         {"▶ Koʻrish", "▶ Смотреть"},
	"unlock":        {"▶ Ochish · %d⚡", "▶ Открыть · %d⚡"},
	"unlock_early":  {"💎 Erta ochish · %d💎", "💎 Открыть раньше · %d💎"},
	"next_ep":       {"Keyingi qism ▶", "Следующая серия ▶"},
	"ep_title":      {"%d-qism", "Серия %d"},
	"ep_open":       {"Ochiq: %s gacha.", "Открыта до %s."},
	"ep_locked":     {"Ochish %d⚡ turadi, keyin %d soat ochiq turadi. Sizda: %s.", "Открыть стоит %d⚡, потом серия открыта %d ч. У вас: %s."},
	"ep_free":       {"Obunangiz bilan bepul.", "Бесплатно по вашей подписке."},
	"ep_early":      {"Hozircha faqat VIP uchun, %s gacha. Hozir %d💎 evaziga ochish mumkin.", "Пока только для VIP, до %s. Сейчас можно открыть за %d💎."},
	"ep_vip":        {"Bu anime faqat VIP obunachilar uchun.", "Это аниме только для подписчиков VIP."},
	"unlimited":     {"cheksiz", "без лимита"},
	"no_energy":     {"Energiya yetmaydi: %d/%d⚡. Keyingi +1 soat %s da.", "Не хватает энергии: %d/%d⚡. Следующая +1 в %s."},
	"no_crystals":   {"Kristallar yetmaydi. /pay — kristall sotib olish.", "Не хватает кристаллов. /pay — купить кристаллы."},
	"spent":         {"−%d⚡. Qism %d soat ochiq.", "−%d⚡. Серия открыта на %d ч."},
	"spent_c":       {"−%d💎. Qism ochildi.", "−%d💎. Серия открыта."},
	"no_video":      {"Bu qism botga hali yuklanmagan. Uni saytda koʻring — qism siz uchun ochiq.", "Эта серия ещё не загружена в бота. Смотрите её на сайте — она для вас открыта."},
	"video_caption": {"<b>%s</b> · %d-qism", "<b>%s</b> · серия %d"},

	"login_ask":     {"Tensei saytiga kirish soʻraldi: <b>%s</b>.\n\nBu siz boʻlsangiz, tasdiqlang. Havolani sizga boshqa birov yuborgan boʻlsa, «Yoʻq» ni bosing.", "Запрошен вход на сайт Tensei: <b>%s</b>.\n\nЕсли это вы — подтвердите. Если ссылку прислал кто-то другой, нажмите «Нет»."},
	"login_yes":     {"✅ Ha, kirish", "✅ Да, войти"},
	"login_no":      {"✖ Yoʻq", "✖ Нет"},
	"login_done":    {"Tayyor. Brauzerga qayting — sahifa oʻzi ochiladi.", "Готово. Вернитесь в браузер — страница откроется сама."},
	"login_denied":  {"Bekor qilindi: hech kim kirmadi.", "Отменено: вход не выполнен."},
	"login_expired": {"Bu havola eskirgan. Saytda «Telegram orqali kirish» ni yana bosing.", "Ссылка устарела. Нажмите на сайте «Войти через Telegram» ещё раз."},
	"device_any":    {"nomaʼlum brauzer", "неизвестный браузер"},

	"profile":       {"<b>%s</b>\n%s-rang · %d-daraja · XP %d/%d\n⚡ %s\n✨ Neon %d · 💎 %d\n%s", "<b>%s</b>\nранг %s · уровень %d · XP %d/%d\n⚡ %s\n✨ Neon %d · 💎 %d\n%s"},
	"tier_free":     {"Obuna yoʻq.", "Подписки нет."},
	"tier_until":    {"%s %s gacha.", "%s до %s."},
	"energy_next":   {"%d/%d, keyingi +1 soat %s da", "%d/%d, следующая +1 в %s"},
	"energy_full":   {"%d/%d, toʻla", "%d/%d, полная"},
	"daily":         {"🎁 Kunlik sovgʻa", "🎁 Ежедневная награда"},
	"daily_done":    {"🎁 %d-kun sovgʻasi: %s. Ertaga yana keling!", "🎁 Награда за день %d: %s. Приходите завтра!"},
	"daily_already": {"Bugungi sovgʻa allaqachon olingan. Ertaga yana keling!", "Сегодняшняя награда уже получена. Приходите завтра!"},
	"btn_pay":       {"💎 Toʻlov", "💎 Оплата"},
	"btn_notify":    {"🔔 Xabarlar", "🔔 Уведомления"},
	"btn_me":        {"👤 Profil", "👤 Профиль"},

	"pay_menu":   {"Kristallar va obuna. Toʻlov InPay orqali; toʻlagandan keyin hammasi avtomatik qoʻshiladi.", "Кристаллы и подписка. Оплата через InPay; после оплаты всё зачислится само."},
	"pay_off":    {"Toʻlov hozircha ishlamayapti. Keyinroq urinib koʻring.", "Оплата сейчас недоступна. Попробуйте позже."},
	"pay_down":   {"Toʻlov tizimi javob bermadi. Birozdan keyin yana urinib koʻring.", "Платёжная система не ответила. Попробуйте чуть позже."},
	"pay_ready":  {"Toʻlov tayyor: <b>%s soʻm</b> — %s.", "Счёт готов: <b>%s сум</b> — %s."},
	"pay_btn":    {"Toʻlash", "Оплатить"},
	"pack":       {"💎 %d — %s soʻm", "💎 %d — %s сум"},
	"pack_what":  {"%d kristall", "%d кристаллов"},
	"plan":       {"%s · %d oy — %s soʻm", "%s · %d мес. — %s сум"},
	"plan_what":  {"%s, %d oy", "%s, %d мес."},
	"tier_name":  {"Premium", "Premium"},
	"tier_vname": {"VIP", "VIP"},

	"notify_menu": {"Qaysi xabarlarni yuboray? Bosib yoqing yoki oʻchiring.", "Какие уведомления присылать? Нажмите, чтобы включить или выключить."},
	"n_episode":   {"Yangi qismlar", "Новые серии"},
	"n_energy":    {"Energiya toʻldi", "Энергия восстановилась"},
	"n_streak":    {"Seriya uzilmoqda", "Серия дней прерывается"},
	"n_subscription": {
		"Obuna tugayapti", "Подписка заканчивается",
	},
	"n_vip":    {"VIP kristallari", "Кристаллы VIP"},
	"n_quests": {"Yangi topshiriqlar", "Новые задания"},

	"lang_set": {"Til: oʻzbekcha.", "Язык: русский."},

	"stats":        {"<b>Bugun</b> (Toshkent vaqti)\nYangi: %d · Faol: %d\nToʻlovlar: %d · %s soʻm\n\nJami foydalanuvchi: %d\nBotda: %d", "<b>Сегодня</b> (время Ташкента)\nНовых: %d · Активных: %d\nОплат: %d · %s сум\n\nВсего пользователей: %d\nВ боте: %d"},
	"setvideo_use": {"Videoni yuboring, izohiga: /setvideo <qism id>", "Отправьте видео с подписью: /setvideo <id серии>"},
	"setvideo_ok":  {"Saqlandi: %s, %d-qism.", "Сохранено: %s, серия %d."},
	"no_episode":   {"Bunday qism topilmadi.", "Такой серии нет."},

	"inline_watch": {"▶ Botda koʻrish", "▶ Смотреть в боте"},

	// Notifications.
	"note_episode":      {"📺 <b>%s</b>: %d-qism chiqdi%s.", "📺 <b>%s</b>: вышла серия %d%s."},
	"note_fandub":       {" (%s)", " (%s)"},
	"note_energy":       {"⚡ Energiya toʻldi: %d/%d. Koʻrishni davom ettiring!", "⚡ Энергия восстановилась: %d/%d. Можно смотреть дальше!"},
	"note_streak":       {"🔥 %d kunlik seriyangiz bugun yarim tunda uziladi. Bugungi sovgʻani oling!", "🔥 Ваша серия из %d дн. прервётся в полночь. Заберите сегодняшнюю награду!"},
	"note_subscription": {"Obunangiz %s da tugaydi. Uzaytirish uchun pastdagi tugmani bosing.", "Ваша подписка заканчивается %s. Продлить можно кнопкой ниже."},
	"note_vip":          {"💎 VIP bonusi: +%d kristall hisobingizga qoʻshildi.", "💎 Бонус VIP: +%d кристаллов на вашем счёте."},
	"note_quests":       {"📜 Bugungi topshiriqlar yangilandi.", "📜 Задания на сегодня обновились."},
	"btn_quests":        {"Topshiriqlar", "Задания"},
	"btn_renew":         {"Uzaytirish", "Продлить"},
	"btn_site":          {"Saytga oʻtish", "Перейти на сайт"},
}

// T formats the message key in lang.
func T(l Lang, key string, args ...any) string {
	pair, ok := texts[key]
	if !ok {
		return key
	}
	f := pair[0]
	if l == RU {
		f = pair[1]
	}
	if len(args) == 0 {
		return f
	}
	return fmt.Sprintf(f, args...)
}

// esc escapes text for Telegram HTML.
func esc(s string) string { return html.EscapeString(s) }

// som formats an amount with spaces between thousands: 25 000.
func som(n int64) string {
	s := strconv.FormatInt(n, 10)
	if n < 0 {
		return "-" + som(-n)
	}
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(' ')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// clock is a Tashkent time of day, with the date when it is not today.
func clock(t, now time.Time) string {
	t, now = t.In(tz.Tashkent), now.In(tz.Tashkent)
	if tz.DayKey(t) == tz.DayKey(now) {
		return t.Format("15:04")
	}
	return t.Format("02.01 15:04")
}

// date is a Tashkent calendar date.
func date(t time.Time) string { return t.In(tz.Tashkent).Format("02.01.2006") }

// Site builds links to the website in the user's language: Russian lives on
// the ru. subdomain.
type Site struct{ base *url.URL }

func NewSite(base string) Site {
	u, err := url.Parse(strings.TrimRight(base, "/"))
	if err != nil || u.Host == "" {
		u = &url.URL{Scheme: "http", Host: "localhost:3000"}
	}
	return Site{base: u}
}

// URL returns path on the site for lang.
func (s Site) URL(l Lang, path string) string {
	u := *s.base
	if l == RU && !strings.HasPrefix(u.Host, "ru.") {
		u.Host = "ru." + u.Host
	}
	u.Path = path
	return u.String()
}

// Base is the site origin for lang (payments return here).
func (s Site) Base(l Lang) string { return strings.TrimRight(s.URL(l, ""), "/") }

// Abs makes a stored asset path absolute ("" when it cannot be).
func (s Site) Abs(p string) string {
	switch {
	case strings.HasPrefix(p, "https://"):
		return p
	case strings.HasPrefix(p, "/"):
		return s.URL(UZ, p)
	}
	return ""
}
