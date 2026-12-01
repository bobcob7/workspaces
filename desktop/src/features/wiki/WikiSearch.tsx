import { Button, MenuItem, Popover, TextField } from "@mui/material";
import { useState, type FormEvent, type JSX, type MouseEvent } from "react";
import type { WikiSearchHit } from "../../api";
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

const wikilinkPattern = new RegExp(wikilinkSource, "g");
const codeFencePattern = /`{3,}[^\n]*/g;

/** A snippet's text without its Markdown markers: a wikilink shows its label or target, code fence lines go. */
export const plainSnippet = (text: string): string =>
  text.replace(codeFencePattern, "").replace(wikilinkPattern, (_match, target: string, _fragment: string | undefined, label: string | undefined) => label ?? target);

const Snippet = ({ hit }: { readonly hit: WikiSearchHit }): JSX.Element => (
  <p className={styles.snippet}>
    {highlightParts(hit.snippet, hit.highlights).map((part, index) =>
      part.marked ? <mark key={index}>{plainSnippet(part.text)}</mark> : <span key={index}>{plainSnippet(part.text)}</span>,
    )}
  </p>
);

const SyntaxHelp = (): JSX.Element => {
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  return (
    <>
      <Button size="small" className={styles.action} onClick={(event: MouseEvent<HTMLElement>) => setAnchor(event.currentTarget)}>
        Syntax
      </Button>
      <Popover open={anchor !== null} anchorEl={anchor} onClose={() => setAnchor(null)} aria-label="Search syntax">
        <table className={styles.help}>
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
      </Popover>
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
        <TextField
          size="small"
          fullWidth
          label="Search the wiki"
          value={query}
          onChange={(event) => setQuery(event.target.value)}
          slotProps={{ htmlInput: { "aria-describedby": search.error === null ? undefined : "wiki-search-error" } }}
        />
        <Button type="submit" variant="contained" size="small" className={styles.action}>
          Search
        </Button>
        <SyntaxHelp />
      </form>
      <div className={styles.controls}>
        <div className={styles.chips} role="group" aria-label="Search scopes">
          {scopes.map((item) => (
            <button
              key={item.scope}
              type="button"
              className={styles.chip}
              aria-pressed={chosen.includes(item.scope)}
              onClick={() => toggle(item.scope)}
            >
              {item.scope}
            </button>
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
        <p id="wiki-search-error" role="alert" className={styles.error}>
          {search.error.message}
          {typeof search.error.details?.column === "number" ? ` (column ${search.error.details.column})` : ""}
        </p>
      )}
      {search.loading && <p className={styles.status}>Searching...</p>}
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
