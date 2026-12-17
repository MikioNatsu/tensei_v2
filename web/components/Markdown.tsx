// A small Markdown renderer for news posts, built from React elements (no raw
// HTML). Supports headings, paragraphs, lists, quotes, rules, **bold**,
// *italic*, `code`, links and images. Links and images must be http(s) or a
// site path.
import type { ReactNode } from "react";

function safeURL(u: string): string | null {
  const v = u.trim();
  if (v.startsWith("/") && !v.startsWith("//")) return v;
  try {
    const url = new URL(v);
    return url.protocol === "https:" || url.protocol === "http:" ? url.toString() : null;
  } catch {
    return null;
  }
}

const INLINE = /(!?\[([^\]]*)\]\(([^)\s]+)\))|(\*\*([^*]+)\*\*)|(\*([^*]+)\*)|(_([^_]+)_)|(`([^`]+)`)/g;

function inline(text: string, key: string): ReactNode[] {
  const out: ReactNode[] = [];
  let last = 0;
  let i = 0;
  for (const m of text.matchAll(INLINE)) {
    const at = m.index ?? 0;
    if (at > last) out.push(text.slice(last, at));
    const k = `${key}-${i++}`;
    if (m[1]) {
      const href = safeURL(m[3]);
      if (!href) out.push(m[2]);
      else if (m[1].startsWith("!")) {
        // eslint-disable-next-line @next/next/no-img-element
        out.push(<img key={k} src={href} alt={m[2]} loading="lazy" />);
      } else {
        const external = !href.startsWith("/");
        out.push(
          <a key={k} href={href} {...(external ? { target: "_blank", rel: "noopener noreferrer nofollow" } : {})}>
            {m[2]}
          </a>,
        );
      }
    } else if (m[4]) out.push(<strong key={k}>{inline(m[5], k)}</strong>);
    else if (m[6]) out.push(<em key={k}>{inline(m[7], k)}</em>);
    else if (m[8]) out.push(<em key={k}>{inline(m[9], k)}</em>);
    else if (m[10]) out.push(<code key={k}>{m[11]}</code>);
    last = at + m[0].length;
  }
  if (last < text.length) out.push(text.slice(last));
  return out;
}

type Block =
  | { t: "h"; level: number; text: string }
  | { t: "p"; text: string }
  | { t: "quote"; text: string }
  | { t: "ul" | "ol"; items: string[] }
  | { t: "hr" };

function blocks(src: string): Block[] {
  const lines = src.replace(/\r\n?/g, "\n").split("\n");
  const out: Block[] = [];
  let para: string[] = [];
  const flush = () => {
    if (para.length) out.push({ t: "p", text: para.join(" ") });
    para = [];
  };
  for (const raw of lines) {
    const line = raw.trimEnd();
    let m: RegExpMatchArray | null;
    if (!line.trim()) {
      flush();
    } else if ((m = line.match(/^(#{1,4})\s+(.*)$/))) {
      flush();
      out.push({ t: "h", level: m[1].length, text: m[2] });
    } else if (/^(-{3,}|\*{3,})$/.test(line.trim())) {
      flush();
      out.push({ t: "hr" });
    } else if ((m = line.match(/^\s*[-*]\s+(.*)$/)) || (m = line.match(/^\s*\d+[.)]\s+(.*)$/))) {
      flush();
      const kind = /^\s*\d/.test(line) ? "ol" : "ul";
      const prev = out[out.length - 1];
      if (prev && prev.t === kind) prev.items.push(m[1]);
      else out.push({ t: kind, items: [m[1]] });
    } else if ((m = line.match(/^>\s?(.*)$/))) {
      flush();
      const prev = out[out.length - 1];
      if (prev && prev.t === "quote") prev.text += " " + m[1];
      else out.push({ t: "quote", text: m[1] });
    } else {
      para.push(line.trim());
    }
  }
  flush();
  return out;
}

export function Markdown({ source, className }: { source: string; className?: string }) {
  return (
    <div className={className}>
      {blocks(source).map((b, i) => {
        const k = String(i);
        switch (b.t) {
          case "h": {
            // h1 is the page title, so post headings start at h2.
            const Tag = (["h2", "h2", "h3", "h4"] as const)[b.level - 1];
            return <Tag key={k}>{inline(b.text, k)}</Tag>;
          }
          case "p":
            return <p key={k}>{inline(b.text, k)}</p>;
          case "quote":
            return <blockquote key={k}>{inline(b.text, k)}</blockquote>;
          case "hr":
            return <hr key={k} />;
          case "ul":
          case "ol": {
            const List = b.t;
            return (
              <List key={k}>
                {b.items.map((it, j) => (
                  <li key={j}>{inline(it, `${k}-${j}`)}</li>
                ))}
              </List>
            );
          }
        }
      })}
    </div>
  );
}
