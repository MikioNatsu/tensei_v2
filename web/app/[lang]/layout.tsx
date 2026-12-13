import type { Metadata, Viewport } from "next";
import { Manrope, Unbounded } from "next/font/google";
import { Hud } from "@/components/Hud";
import { Providers } from "@/components/providers";
import { getDict } from "@/lib/dict";
import { langs } from "@/lib/i18n";
import "../globals.css";

// Both families cover Cyrillic for ru.tensei.uz.
const display = Unbounded({
  variable: "--font-display",
  subsets: ["latin", "cyrillic"],
  weight: ["600", "800"],
});

const body = Manrope({
  variable: "--font-body",
  subsets: ["latin", "cyrillic"],
});

export function generateStaticParams() {
  return langs.map((lang) => ({ lang }));
}

export async function generateMetadata(): Promise<Metadata> {
  const d = await getDict();
  return {
    title: { default: d.meta.title, template: "%s | Tensei" },
    description: d.meta.description,
  };
}

export const viewport: Viewport = {
  themeColor: "#0c0a24",
};

export default async function RootLayout({ children }: LayoutProps<"/[lang]">) {
  const d = await getDict();
  return (
    <html lang={d.lang} className={`${display.variable} ${body.variable}`}>
      <body>
        <Providers dict={d}>
          <Hud />
          {children}
        </Providers>
      </body>
    </html>
  );
}
