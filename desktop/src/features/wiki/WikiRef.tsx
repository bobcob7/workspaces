import type { JSX } from "react";
import type { WikiPageSummary } from "../../api";
import { ChipButton } from "../../ui/ChipButton";
import { WikiIcon } from "../../ui/icons";
import { useAppDispatch, useAppSelector, type RootState } from "../../store";
import { openReference } from "./wikiSlice";

export interface WikiRefProps {
  /** The reference as the text said it, `@wiki:<scope>/<path>` or `@wiki:wp-<id>`. */
  readonly reference: string;
}

/** The page a reference names, from the pages the store has read: by its ref or by its bare id. */
const findPage = (wiki: RootState["wiki"], reference: string): WikiPageSummary | undefined => {
  const id = reference.replace(/^@wiki:/, "");
  const pages: readonly WikiPageSummary[] = [
    ...Object.values(wiki.pages),
    ...Object.values(wiki.pagesByScope).flat(),
    ...Object.values(wiki.conversationPages)
      .flat()
      .map((item) => item.page),
  ];
  return pages.find((page) => page.ref === reference || page.id === id);
};

/**
 * A `@wiki:` reference as a chip that opens its page in the Wiki section
 * (design.md Conversation references). It names the page by its title; an
 * id the store doesn't know shows "Wiki page not found", never the id.
 */
export const WikiRef = ({ reference }: WikiRefProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const page = useAppSelector((s) => findPage(s.wiki, reference));
  if (page === undefined) {
    return (
      <ChipButton icon={<WikiIcon />} onClick={() => void dispatch(openReference(reference))}>
        Wiki page not found
      </ChipButton>
    );
  }
  return (
    <ChipButton icon={<WikiIcon />} onClick={() => void dispatch(openReference(reference))}>
      <span className="sr-only">Open wiki page</span> {page.title}
    </ChipButton>
  );
};
