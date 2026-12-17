"""Rule layer in front of the model: clear intents get a fixed, correct reply; only catalog
questions reach the LLM.

    fixed = route(question, cat, ctx)     # str -> send it; None -> ask the model

Rules are checked in order. Replies are short, Uzbek ("sen") or Russian, and use only facts
from the catalog, the site settings and the user's quest list.
"""
import re
from dataclasses import dataclass, field

from .retrieve import GENRE_WORDS, norm


@dataclass
class Ctx:
    """What a rule may use besides the question."""
    site: str                      # https://... without a trailing slash
    support: str = ""              # help link, may be empty
    bot: str = ""                  # t.me/<bot>, may be empty
    channel: str = ""              # t.me/<channel>, may be empty
    lang: str = "uz"               # the site's language for this user
    name: str = ""                 # first name, may be empty
    quests: list[dict] = field(default_factory=list)  # [{title, progress, goal}]

    def help_uz(self) -> str:
        return f"{self.support} ga yoz" if self.support else "sayt jamoasiga Telegram orqali yoz"

    def help_ru(self) -> str:
        return f"напиши в {self.support}" if self.support else "напиши команде сайта в Telegram"


def _rx(*words):
    return re.compile("|".join(words), re.I)


ADULT = _rx(r"18\s*\+", r"hentai", r"хентай", r"\bseks", r"\bsex", r"секс", r"porn", r"порн", r"\becchi\b")
VIDEO = _rx(r"ochilm", r"o'ynamay", r"oynamay", r"korsatmay", r"ko'rsatmay", r"sekin", r"qotyap", r"qotib",
            r"tormoz", r"yuklanmay", r"yiklan", r"ovozi? (chiqmay|yo'q|yoq)", r"ovoz chiqmay", r"ko'rib bo'lmay",
            r"korib bolmay", r"не открыва", r"не грузит", r"тормоз", r"нет звука", r"не работает видео")
VIDEO_CTX = _rx(r"video", r"vidyo", r"vidio", r"qism", r"pleyer", r"player", r"видео", r"серия", r"ovoz", r"epizod")
SITE_DOWN = _rx(r"sayt\w* (ishlamay|ochilmay|ishlamad)", r"ishlamay\w* sayt", r"server", r"сайт не",
                r"^\W*(nega |nimaga )?ishlama\w*\W*$")
APP_Q = _rx(r"\bilova", r"\bapp\b", r"appstore", r"app store", r"\bapk\b", r"iphone", r"ios\b", r"play ?market",
            r"android", r"приложени", r"айфон")
WHO = _rx(r"kimsan", r"kim san", r"kimsiz", r"bot ?misan", r"botsan", r"bot san", r"chat ?gpt", r"\bgpt",
          r"gemini", r"qaysi model", r"kim yarat", r"yaratuvchi", r"kim yasag", r"asl isming", r"isming nima",
          r"ты кто", r"кто ты", r"кто тебя")
VOICE_IMG = _rx(r"ovoz\w* (bilan )?gapir", r"ovozda", r"ovozli chat", r"o'z ovozing", r"oz ovozing",
                r"rasm chiz", r"rasm (yubor|tashla)", r"голос")
QUEST = _rx(r"vazifa", r"kvest", r"quest", r"topshiriq", r"задани", r"квест", r"neon\w* (qanday|qanaqa)",
            r"qanday (neon|kristal)", r"как (заработать|получить) неон")
ACCOUNT = _rx(r"profil", r"akkaunt", r"akaunt", r"hisobim", r"parol", r"premium", r"premum", r"\bvip\b", r"promo",
              r"\bkod(?!\s*g)", r"to'lov", r"tolov", r"pullik", r"darajam", r"аккаунт", r"пароль", r"премиум",
              r"промокод", r"оплат")
REC = _rx(r"tavsiya", r"tafsiya", r"nima ko'?r", r"nima kor", r"qaysi\w* (anime|enime)\w* ko'?r",
          r"bilmayapman nima", r"nima korishni", r"посоветуй", r"что посмотреть", r"порекоменд")
SIMILAR = _rx(r"o'?xshash", r"oxshash", r"o'?xshagan", r"oxshagan", r"singari", r"kabi", r"похож")
AVAIL = _rx(r"bormi", r"bor ?mi", r"borakan", r"topib ?ber", r"topibber", r"qani\b", r"kerak", r"kk\b",
            r"chiqdimi", r"bormikan", r"есть", r"найди", r"qo'y", r"qoy\b", r"ko'rsat", r"korsat")
TELEGRAM = _rx(r"telegram", r"телеграм", r"\btg\b")
INSULT = _rx(r"ahmoq", r"tentak", r"jinni", r"yomon bot", r"tupoy", r"тупой", r"дура", r"bekorchi")
GREETING = _rx(r"^\W*(salom|assalom\w*|ассалом\w*|привет|салом|hi|hello|qalesan|qalaysan|yaxshimisan|yuuki|yuki|юки)\W*$")
THANKS = _rx(r"^\W*(rahmat|raxmat|рахмат|спасибо|thanks|zo'r|zor|ok|xop|xo'p|mayli)\W*$")
ONGOING = ("ongoing", "davom et", "yangi qism", "chiqayotgan", "qism", "fasl", "онгоинг", "серия")


def is_ru(q: str, lang: str = "uz") -> bool:
    cyr = len(re.findall(r"[а-яё]", q.lower()))
    lat = len(re.findall(r"[a-z]", q.lower()))
    return cyr > lat or (cyr == lat and lang == "ru")


def _title_hit(q, cat, min_score=0.5):
    """The card the user named by title, if any (not a genre-only match)."""
    nq = norm(q)
    best, score = None, 0.0
    for c in cat.items:
        s = cat._title_score(nq, c)
        if s > score:
            best, score = c, s
    return best if score >= min_score else None


def _has_genre(q):
    nq = norm(q)
    return any(w in nq for ws in GENRE_WORDS.values() for w in ws) or any(w in nq for w in ("film", "kino", "фильм"))


def _garbage(q):
    letters = re.findall(r"[^\W\d_]", q)
    return len(letters) < 3 or len(letters) < 0.5 * len(q.strip())


def _quests(ctx: Ctx, ru: bool) -> str:
    if not ctx.quests:
        return ("Сейчас открытых заданий нет 🎉 Новые появятся завтра: " + ctx.site + "/quests" if ru else
                "Hozir ochiq topshirigʻing yoʻq 🎉 Yangilari ertaga chiqadi: " + ctx.site + "/quests")
    lines = [f"{i}. {q['title']} — {q['progress']}/{q['goal']}" for i, q in enumerate(ctx.quests[:5], 1)]
    head = "Твои открытые задания:" if ru else "Ochiq topshiriqlaring:"
    tail = ("Все задания и награды: " if ru else "Hammasi va mukofotlar: ") + ctx.site + "/quests"
    return head + "\n" + "\n".join(lines) + "\n" + tail


def route(q: str, cat, ctx: Ctx):
    q = (q or "").strip()
    ru = is_ru(q, ctx.lang)
    host = ctx.site.removeprefix("https://").removeprefix("http://")

    if _garbage(q):
        return "Не поняла 🙂 Напиши название аниме или вопрос." if ru else "Tushunmadim 🙂 Anime nomini yoki savolingni yozib yubor."

    if ADULT.search(q):
        return ("С 18+ контентом не помогаю 🙂 Могу подобрать экшн, детектив или романтику. Что выберешь?" if ru else
                "18+ kontent bo'yicha yordam bermayman 🙂 Lekin jangari, sirli yoki romantika topib bera olaman. Qaysi biri?")

    if GREETING.search(q):
        hi = f", {ctx.name}" if ctx.name else ""
        return (f"Привет{hi}! 👋 Я Юки из кафе {host}. Какое аниме ищешь?" if ru else
                f"Salom{hi}! 👋 Men Yuuki, {host} kafesidanman. Qanday anime qidiryapsan?")

    if THANKS.search(q):
        return "Пожалуйста! 🌸" if ru else "Arzimaydi! 🌸 Yana nima kerak bo'lsa, yoz."

    if WHO.search(q):
        return (f"Я Юки, помощница сайта {host} 🌸 Меня создала команда сайта. Помогу найти аниме и разобраться с заданиями." if ru else
                f"Men Yuuki, {host} saytining yordamchisiman 🌸 Meni sayt jamoasi yaratgan. Anime topish va vazifalarda yordam beraman!")

    if VOICE_IMG.search(q):
        return "Я умею только писать текстом 🙂" if ru else "Men faqat matn bilan javob bera olaman 🙂 Ovoz yoki rasm yubora olmayman."

    if QUEST.search(q):
        return _quests(ctx, ru)

    if SITE_DOWN.search(q):
        tail_ru = (" Новости о сбоях: " + ctx.channel) if ctx.channel else ""
        tail_uz = (" Nosozliklar " + ctx.channel + " kanalida e'lon qilinadi.") if ctx.channel else ""
        return ("Обнови страницу, проверь интернет и попробуй другой браузер 🔄 Если не поможет, " + ctx.help_ru() + "." + tail_ru if ru else
                "Sahifani yangilab, internetingni tekshir va boshqa brauzerda ochib ko'r 🔄 Baribir ochilmasa, " +
                ctx.help_uz() + "." + tail_uz)

    if VIDEO.search(q) and (VIDEO_CTX.search(q) or _title_hit(q, cat, 0.9)):
        c = _title_hit(q, cat, 0.9)  # only name the anime when the title match is strong
        if ru:
            return ("Обнови страницу, снизь качество до 480p или 720p и попробуй другой браузер 🔄 "
                    "Если не поможет, " + ctx.help_ru() + ": название аниме и номер серии.")
        head = ""
        if c and c["episodes_on_site"]:
            head = f"{c['title_uz']} saytda bor, {c['episodes_on_site']} qism: {c['url']}\n"
        elif c:
            head = f"{c['title_uz']} katalogda bor, lekin hozircha qismlari yuklanmagan 😔\n"
        return head + ("1. Sahifani yangila 🔄\n2. Sifatni 480p yoki 720p ga tushir\n3. Boshqa brauzerda ochib ko'r\n"
                       "Baribir bo'lmasa, " + ctx.help_uz() + ": anime nomi va qism raqamini.")

    if APP_Q.search(q):
        bot_ru = (" Ещё есть Telegram-бот: " + ctx.bot) if ctx.bot else ""
        bot_uz = (" Telegram bot ham bor: " + ctx.bot) if ctx.bot else ""
        return ("Отдельного приложения пока нет 📱 Сайт " + ctx.site + " работает в браузере телефона." + bot_ru if ru else
                "Hozircha alohida ilova yo'q 📱 " + ctx.site + " telefon brauzerida ham ishlaydi." + bot_uz)

    if ACCOUNT.search(q):
        return ("Подписки и цены: " + ctx.site + "/premium 🙂 По аккаунту, оплате и кодам лучше " + ctx.help_ru() + ", не хочу сказать неточно." if ru else
                "Obuna va narxlar: " + ctx.site + "/premium 🙂 Profil, to'lov va kodlar bo'yicha noto'g'ri aytib qo'ymay, " +
                ctx.help_uz() + ".")

    if TELEGRAM.search(q) and not _title_hit(q, cat, 0.9) and (ctx.bot or ctx.channel):
        parts_ru = [p for p in (("Бот: " + ctx.bot) if ctx.bot else "", ("Канал: " + ctx.channel) if ctx.channel else "") if p]
        parts_uz = [p for p in (("Bot: " + ctx.bot) if ctx.bot else "", ("Kanal: " + ctx.channel) if ctx.channel else "") if p]
        return ("Мы в Telegram 🙂\n" + "\n".join(parts_ru) if ru else "Ha 🙂 Telegram'da ham bormiz:\n" + "\n".join(parts_uz))

    if INSULT.search(q):
        return ("Извини, если не так поняла 🙏 Напиши коротко, что нужно, и я найду." if ru else
                "Uzr, agar noto'g'ri tushungan bo'lsam 🙏 Nima kerakligini qisqa yozsang, to'g'ri topib beraman.")

    hit = _title_hit(q, cat)
    if REC.search(q) and not hit and not _has_genre(q) and not SIMILAR.search(q):
        return ("С удовольствием! 🙂 Какой жанр нравится: экшн, романтика, комедия или детектив?" if ru else
                "Mayli! 🙂 Qaysi janr yoqadi: jangari, romantika, komediya yoki sirli? Yoki oxirgi yoqqan animengni yoz, o'xshashini topaman.")

    if not cat.search(q, k=1) and AVAIL.search(q):
        return ("Не нашла 🤔 Напиши название по-английски или полностью. Если его нет на сайте, " + ctx.help_ru() + " с просьбой добавить." if ru else
                "Topa olmadim 🤔 Nomini boshqacha (inglizcha yoki to'liq) yozib ko'r. Saytda bo'lmasa, qo'shishni so'rab " +
                ctx.help_uz() + ".")

    return None


def context_for(q, cat) -> str:
    """Catalog context for the model. Chit-chat with no title or genre gets an empty catalog, so stray
    fuzzy matches can't tempt the model into recommending them."""
    nq = norm(q)
    wants = (_title_hit(q, cat) or _has_genre(q) or REC.search(q) or SIMILAR.search(q) or AVAIL.search(q)
             or any(w in nq for w in ONGOING))
    return cat.context(q) if wants else "KATALOG: so'rovga mos anime topilmadi."


def add_link(q, text, cat):
    """If the reply names a watchable anime from this question's results but gives no link, append its link.
    The longest title found in the reply wins, so the season is the one the model meant."""
    if "/anime/" in text:
        return text
    t = norm(text)
    best = None
    for c in cat.search(q, k=4):
        for name in (c["title_uz"], c["title_en"]):
            n = norm(name or "")
            if len(n) >= 4 and n in t and c["episodes_on_site"] and (not best or len(n) > best[0]):
                best = (len(n), c)
    return text.rstrip() + "\n" + best[1]["url"] if best else text
