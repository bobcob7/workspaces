import { Alert, Button, MenuItem, Popover, TextField, useMediaQuery } from "@mui/material";
import { useState, type FormEvent, type JSX, type MouseEvent } from "react";
import type { WikiSearchHit } from "../../api";
import { BottomSheet } from "../../ui/Drawer";
import { ChipButton } from "../../ui/ChipButton";
import { Spinner } from "../../ui/Spinner";
import { PHONE_QUERY } from "../../styles/breakpoints";
import { useAppDispatch, useAppSelector } from "../../store";
import { wikilinkSource } from "./wikiLinks";
import { runSearch, wikiLinkOpened } from "./wikiSlice";
import { wikiSorts, type WikiSort } from "./wikiTypes";
import styles from "./WikiSearch.module.css";

/** The query syntax of design.md Search, one row per filter, shown by the Syntax button. */
export const syntaxHelp: readonly { readonly syntax: string; readonly meaning: string }[] = [
  { syntax: "word, word*", meaning: "pages containing the word; * matches a prefix" },
  { syntax: '"two words"', meaning: "the words in that order" },
  { syntax: "AND, OR, NOT, -word, ( )", meaning: "combine and group (AND and OR in capitals)" },
  { syntax: "title:word or title:\"a b\"", meaning: "the title contains the word or phrase" },
  { syntax: "path:runbooks/", meaning: "the path starts with runbooks/ (path:runbooks/* matches a pattern)" },
  { syntax: "tag:ops", meaning: "the page has the tag" },
  { syntax: "scope:local, scope:project:infra, scope:project", meaning: "the page's scope, or its kind" },
  { syntax: "id:wp-3f9a0c1d2e4b", meaning: "the page id" },
  { syntax: "links:<target>", meaning: "pages that link to the target" },
  { syntax: "linkedfrom:<target>", meaning: "pages the target links to" },
  { syntax: "updated:>2026-11-01, updated:7d", meaning: "updated after a date, or within the last n days (h, d, w)" },
  { syntax: "created:<2026-11-30", meaning: "created before a date, same forms as updated" },
  { syntax: "is:orphan, is:broken, is:provisional, is:stale", meaning: "pages with that state" },
  { syntax: "fm.owner:ops", meaning: "front matter key owner equals or contains ops" },
];

/** The text of a hit's snippet cut at its highlights, which are rune offsets (design.md Snippets). */
export const highlightParts = (snippet: string, highlights: WikiSearchHit["highlights"]): readonly { readonly text: string; readonly marked: boolean }[] => {
  const runes = Array.from(snippet);
  const parts: { text: string; marked: boolean }[] = [];
  const push = (from: number, to: number, marked: boolean): void => {
    if (to > from) {
      parts.push({ text: runes.slice(from, to).join(""), marked });
    }
  };
  let at = 0;
  for (const [start, end] of highlights) {
    const from = Math.max(start, at);
    const to = Math.min(end, runes.length);
    if (to <= from) {
      continue;
    }
    push(at, from, false);
    push(from, to, true);
    at = to;
  }
  push(at, runes.length, false);
  return parts;
};

const sortLabels: Readonly<Record<WikiSort, string>> = { relevance: "Relevance", updated: "Recently updated", title: "Title" };

/** Markup a snippet shows as plain text: wikilinks, Markdown links, code fence lines, heading and mermaid markers, and stray wikilink brackets. */
const markupPattern = new RegExp(
  [
    wikilinkSource,
    /!?\[([^\]\n]*)\]\([^)\n]*\)/.source,
    /`{3,}[^\n]*/.source,
    /^#{1,6}[ \t]+/.source,
    /(?:flowchart|graph)[ \t]+(?:TD|TB|BT|LR|RL)\b/.source,
    /[ \t]*-->[ \t]*/.source,
    /\[\[|\]\]/.source,
  ].join("|"),
  "gm",
);

export interface SnippetPart {
  readonly text: string;
  readonly marked: boolean;
}

/** The text a piece of markup shows: a wikilink its label or target, a Markdown link its text, a mermaid arrow a space, the rest nothing. */
const displayOf = (markup: string, groups: readonly (string | undefined)[]): string => {
  const [target, , label, linkText] = groups;
  if (target !== undefined) {
    return label ?? target;
  }
  if (linkText !== undefined) {
    return linkText;
  }
  return markup.includes("-->") ? " " : "";
};

const runsOf = (runes: readonly string[], from: number, to: number, isMarked: (index: number) => boolean): SnippetPart[] => {
  const parts: SnippetPart[] = [];
  for (let index = from; index < to; index++) {
    const marked = isMarked(index);
    const last = parts.at(-1);
    const rune = runes[index] ?? "";
    if (last?.marked === marked) {
      parts[parts.length - 1] = { text: last.text + rune, marked };
    } else {
      parts.push({ text: rune, marked });
    }
  }
  return parts;
};

/**
 * A snippet as runs of text, marked or not, with its markup shown as plain text. The highlights are rune
 * offsets into the raw snippet, so markup is found there first; a piece of markup is marked when any rune of it is.
 */
export const snippetParts = (snippet: string, highlights: WikiSearchHit["highlights"]): readonly SnippetPart[] => {
  const runes = Array.from(snippet);
  const isMarked = (index: number): boolean => highlights.some(([start, end]) => index >= start && index < end);
  const parts: SnippetPart[] = [];
  let cursor = 0;
  for (const match of snippet.matchAll(markupPattern)) {
    const start = Array.from(snippet.slice(0, match.index ?? 0)).length;
    const end = start + Array.from(match[0]).length;
    parts.push(...runsOf(runes, cursor, start, isMarked));
    const shown = displayOf(match[0], match.slice(1));
    if (shown !== "") {
      const marked = [...Array(end - start).keys()].some((offset) => isMarked(start + offset));
      parts.push({ text: shown, marked });
    }
    cursor = end;
  }
  parts.push(...runsOf(runes, cursor, runes.length, isMarked));
  return parts;
};

/** A snippet's text without its markup, as the results show it. */
export const plainSnippet = (text: string): string =>
  snippetParts(text, [])
    .map((part) => part.text)
    .join("")
    .trim();

const Snippet = ({ hit }: { readonly hit: WikiSearchHit }): JSX.Element => (
  <p className={styles.snippet}>
    {snippetParts(hit.snippet, hit.highlights).map((part, index) =>
      part.marked ? <mark key={index}>{part.text}</mark> : <span key={index}>{part.text}</span>,
    )}
  </p>
);

/** The syntax table: a popover on desktop, a bottom sheet on phone (disclosure.md, rule 8). */
const SyntaxHelp = (): JSX.Element => {
  const phone = useMediaQuery(PHONE_QUERY);
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  const close = (): void => setAnchor(null);
  const table = (
    <table className={styles.help} aria-label="Search syntax">
      <tbody>
        {syntaxHelp.map((row) => (
          <tr key={row.syntax}>
            <th scope="row">
              <code>{row.syntax}</code>
            </th>
            <td>{row.meaning}</td>
          </tr>
        ))}
      </tbody>
    </table>
  );
  return (
    <>
      <Button
        variant="outlined"
        size="small"
        className={styles.action}
        aria-haspopup="dialog"
        aria-expanded={anchor !== null}
        onClick={(event: MouseEvent<HTMLElement>) => setAnchor(event.currentTarget)}
      >
        Syntax
      </Button>
      {phone ? (
        <BottomSheet open={anchor !== null} title="Search syntax" onClose={close}>
          {table}
        </BottomSheet>
      ) : (
        <Popover open={anchor !== null} anchorEl={anchor} onClose={close}>
          {table}
        </Popover>
      )}
    </>
  );
};

/** The wiki's search: a query with syntax help, scope chips, an order, and the results with highlighted snippets. */
export const WikiSearch = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const scopes = useAppSelector((s) => s.wiki.scopes);
  const search = useAppSelector((s) => s.wiki.search);
  const [query, setQuery] = useState("");
  const [chosen, setChosen] = useState<readonly string[]>([]);
  const [sort, setSort] = useState<WikiSort>("relevance");
  const submit = (event: FormEvent): void => {
    event.preventDefault();
    void dispatch(runSearch({ query: query.trim(), scopes: chosen, sort }));
  };
  const toggle = (scope: string): void => {
    setChosen((current) => (current.includes(scope) ? current.filter((name) => name !== scope) : [...current, scope]));
  };
  const result = search.result;
  return (
    <section className={styles.root} aria-label="Search">
      <form className={styles.form} onSubmit={submit}>
        {/* A plain search input, not SearchField: this search runs on submit, and SearchField debounces and drops keys typed fast. */}
        <TextField
          type="search"
          size="small"
          fullWidth
          label="Search the wiki"
          value={query}
          onChange={(event) => setQuery(event.target.value)}
          slotProps={{ htmlInput: { "aria-describedby": search.error !== null ? "wiki-search-error" : undefined } }}
        />
        <Button type="submit" variant="contained" size="small" className={styles.action}>
          Search
        </Button>
        <SyntaxHelp />
      </form>
      <div className={styles.controls}>
        <div className={styles.chips} role="group" aria-label="Search scopes">
          {scopes.map((item) => (
            <ChipButton key={item.scope} pressed={chosen.includes(item.scope)} onClick={() => toggle(item.scope)}>
              {item.scope}
            </ChipButton>
          ))}
        </div>
        <TextField select size="small" label="Sort" value={sort} onChange={(event) => setSort(event.target.value as WikiSort)} className={styles.sort}>
          {wikiSorts.map((option) => (
            <MenuItem key={option} value={option}>
              {sortLabels[option]}
            </MenuItem>
          ))}
        </TextField>
      </div>
      {search.error !== null && (
        <Alert severity="error" id="wiki-search-error" className={styles.error}>
          {search.error.message}
          {typeof search.error.details?.column === "number" ? ` (column ${search.error.details.column})` : ""}
        </Alert>
      )}
      {search.loading && <Spinner label="Searching" />}
      {result !== null && (
        <>
          <p className={styles.status}>{`${result.total} ${result.total === 1 ? "result" : "results"}`}</p>
          {result.results.length === 0 && <p className={styles.status}>No pages match.</p>}
          <ul className={styles.results} aria-label="Results">
            {result.results.map((hit) => (
              <li key={hit.page.id}>
                <button type="button" className={styles.result} onClick={() => dispatch(wikiLinkOpened({ id: hit.page.id }))}>
                  <span className={styles.title}>{hit.page.title}</span>
                  <span className={styles.scope}>{hit.page.scope}</span>
                  <span className={styles.path}>{hit.page.path}</span>
                  <Snippet hit={hit} />
                </button>
              </li>
            ))}
          </ul>
        </>
      )}
    </section>
  );
};
