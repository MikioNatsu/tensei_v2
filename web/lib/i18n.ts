// UI text. Uzbek (Latin) is the default site (tensei.uz); Russian is ru.tensei.uz.
// Placeholders: {name} is replaced by fmt().

import type { Lang } from "./types";

const uz = {
  lang: "uz" as Lang,
  locale: "uz-UZ",
  meta: {
    title: "Tensei: anime oʻzbek tilida",
    description: "Anime tomosha qiling, energiya yigʻing, neon shaharda darajangizni oshiring.",
  },
  nav: { home: "Bosh sahifa", catalog: "Katalog", switchLang: "Русский" },
  auth: {
    login: "Telegram orqali kirish",
    loginShort: "Kirish",
    logout: "Chiqish",
    loginTitle: "Kirish",
    loginBody: "Telegram orqali kirsangiz, energiya zaxirangiz kattaroq boʻladi va birinchi kirishda bonus olasiz.",
    loginUnavailable: "Kirish hozircha sozlanmagan.",
    loginFailed: "Kirish amalga oshmadi. Qayta urinib koʻring.",
    level: "{n}-daraja",
  },
  energy: {
    label: "Energiya",
    next: "+1 {t} dan keyin",
    full: "Toʻla",
    unlimited: "Cheksiz",
  },
  home: {
    watch: "Tomosha qilish",
    details: "Batafsil",
    continue: "Davom ettirish",
    latest: "Yangi qismlar",
    top: "Eng yuqori baho",
    popular: "Koʻp koʻrilgan",
    episodeShort: "{n}-qism",
    empty: "Katalog hali boʻsh.",
  },
  catalog: {
    title: "Katalog",
    search: "Anime nomini yozing",
    genre: "Janr",
    kind: "Turi",
    status: "Holati",
    sort: "Saralash",
    any: "Hammasi",
    apply: "Qidirish",
    reset: "Tozalash",
    results: "{n} ta anime",
    empty: "Hech narsa topilmadi. Filtrlarni oʻzgartirib koʻring.",
    prev: "Oldingi",
    next: "Keyingi",
    page: "{p}-sahifa",
    sorts: { new: "Yangi qoʻshilgan", score: "Reyting", popular: "Mashhur", relevance: "Mos kelishi" },
  },
  kinds: { tv: "TV serial", movie: "Film", ova: "OVA", ona: "ONA", special: "Maxsus" } as Record<string, string>,
  statuses: { announced: "Eʼlon qilingan", airing: "Efirda", finished: "Tugagan" } as Record<string, string>,
  anime: {
    episodes: "Qismlar",
    episode: "{n}-qism",
    episodesTotal: "{n} qism",
    score: "Reyting",
    open: "Ochiq",
    early: "VIP erta",
    vipOnly: "Faqat VIP",
    noEpisodes: "Qismlar hali yuklanmagan.",
    original: "Original",
    dub: "Ovoz",
  },
  player: {
    unlock: "Ochish: {cost} ⚡",
    unlockTitle: "{n}-qismni ochish",
    unlockBody: "Bir marta ochsangiz, barcha ovozlarda bir necha kun davomida qayta toʻlamasdan koʻrasiz.",
    openUntil: "{t} gacha ochiq",
    notEnough: "Energiya yetarli emas",
    rechargeBody: "Keyingi ⚡ {t} dan keyin keladi. Toʻliq: {full}.",
    rechargeGuest: "Telegram orqali kiring: energiya zaxirasi kattaroq va bonus bilan.",
    skipOp: "Introni oʻtkazish",
    nextEp: "Keyingi qism",
    autoplay: "Keyingi qism {cost} ⚡ turadi. Ochilsinmi?",
    confirm: "Ochish",
    cancel: "Bekor qilish",
    early: "Bu qism hozir VIP uchun. Hamma uchun {t} da ochiladi.",
    vipOnly: "Bu anime faqat VIP obunachilar uchun. Obunalar tez orada ochiladi.",
    failed: "Video yuklanmadi. Sahifani yangilang.",
    close: "Yopish",
    loading: "Yuklanmoqda",
  },
  common: {
    notFound: "Bu sahifa topilmadi.",
    home: "Bosh sahifaga",
    error: "Nimadir buzildi. Qayta urinib koʻring.",
    retry: "Qayta urinish",
  },
};

export type Dict = typeof uz;

const ru: Dict = {
  lang: "ru",
  locale: "ru-RU",
  meta: {
    title: "Tensei: аниме на узбекском и русском",
    description: "Смотрите аниме, копите энергию и прокачивайтесь в неоновом городе.",
  },
  nav: { home: "Главная", catalog: "Каталог", switchLang: "Oʻzbekcha" },
  auth: {
    login: "Войти через Telegram",
    loginShort: "Войти",
    logout: "Выйти",
    loginTitle: "Вход",
    loginBody: "С аккаунтом Telegram запас энергии больше, а за первый вход дают бонус.",
    loginUnavailable: "Вход пока не настроен.",
    loginFailed: "Не удалось войти. Попробуйте ещё раз.",
    level: "Уровень {n}",
  },
  energy: {
    label: "Энергия",
    next: "+1 через {t}",
    full: "Полная",
    unlimited: "Безлимит",
  },
  home: {
    watch: "Смотреть",
    details: "Подробнее",
    continue: "Продолжить",
    latest: "Новые серии",
    top: "Высокий рейтинг",
    popular: "Популярное",
    episodeShort: "{n} серия",
    empty: "Каталог пока пуст.",
  },
  catalog: {
    title: "Каталог",
    search: "Название аниме",
    genre: "Жанр",
    kind: "Тип",
    status: "Статус",
    sort: "Сортировка",
    any: "Все",
    apply: "Найти",
    reset: "Сбросить",
    results: "Найдено: {n}",
    empty: "Ничего не найдено. Попробуйте изменить фильтры.",
    prev: "Назад",
    next: "Дальше",
    page: "Страница {p}",
    sorts: { new: "Новые", score: "Рейтинг", popular: "Популярные", relevance: "По совпадению" },
  },
  kinds: { tv: "ТВ сериал", movie: "Фильм", ova: "OVA", ona: "ONA", special: "Спешл" },
  statuses: { announced: "Анонс", airing: "Выходит", finished: "Завершён" },
  anime: {
    episodes: "Серии",
    episode: "{n} серия",
    episodesTotal: "Серий: {n}",
    score: "Рейтинг",
    open: "Открыта",
    early: "Раньше для VIP",
    vipOnly: "Только VIP",
    noEpisodes: "Серии ещё не загружены.",
    original: "Оригинал",
    dub: "Озвучка",
  },
  player: {
    unlock: "Открыть: {cost} ⚡",
    unlockTitle: "Открыть {n} серию",
    unlockBody: "Откройте один раз и пересматривайте несколько дней в любой озвучке без повторной оплаты.",
    openUntil: "Открыта до {t}",
    notEnough: "Не хватает энергии",
    rechargeBody: "Следующая ⚡ через {t}. Полностью: {full}.",
    rechargeGuest: "Войдите через Telegram: запас энергии больше, и есть бонус.",
    skipOp: "Пропустить опенинг",
    nextEp: "Следующая серия",
    autoplay: "Следующая серия стоит {cost} ⚡. Открыть?",
    confirm: "Открыть",
    cancel: "Отмена",
    early: "Сейчас серия доступна VIP. Для всех откроется {t}.",
    vipOnly: "Это аниме только для VIP-подписчиков. Подписки скоро появятся.",
    failed: "Видео не загрузилось. Обновите страницу.",
    close: "Закрыть",
    loading: "Загрузка",
  },
  common: {
    notFound: "Страница не найдена.",
    home: "На главную",
    error: "Что-то пошло не так. Попробуйте ещё раз.",
    retry: "Повторить",
  },
};

export const dictionaries: Record<Lang, Dict> = { uz, ru };

export const langs: Lang[] = ["uz", "ru"];

export function isLang(v: string): v is Lang {
  return v === "uz" || v === "ru";
}

export function fmt(s: string, vars: Record<string, string | number>): string {
  return s.replace(/\{(\w+)\}/g, (_, k: string) => String(vars[k] ?? ""));
}

/** The title in the site language, falling back to Uzbek, then the original. */
export function title(a: { title_uz: string; title_ru: string; title_original?: string }, lang: Lang): string {
  return (lang === "ru" ? a.title_ru : a.title_uz) || a.title_uz || a.title_original || "";
}
