import { lang } from "next/root-params";
import { notFound } from "next/navigation";
import { dictionaries, isLang, type Dict } from "./i18n";

/** The dictionary for the current route's language (server only). */
export async function getDict(): Promise<Dict> {
  const l = await lang();
  if (!isLang(l)) notFound();
  return dictionaries[l];
}
