import { NextResponse, type NextRequest } from "next/server";

// The language comes from the host: ru.tensei.uz (or ru.localhost in
// development) is Russian, everything else Uzbek. URLs carry no language
// prefix; the request is rewritten to the app/[lang] tree.
export function proxy(request: NextRequest) {
  const host = (request.headers.get("x-forwarded-host") ?? request.headers.get("host") ?? "").toLowerCase();
  const lang = host.startsWith("ru.") ? "ru" : "uz";
  const url = request.nextUrl.clone();
  url.pathname = `/${lang}${url.pathname === "/" ? "" : url.pathname}`;
  return NextResponse.rewrite(url);
}

export const config = {
  matcher: ["/((?!api/|_next/|favicon.ico|robots.txt|.*\\.(?:png|jpg|jpeg|svg|webp|ico|txt|xml|webmanifest)$).*)"],
};
