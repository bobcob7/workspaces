import type { JSX } from "react";
import { useAppDispatch } from "../../store";
import { openReference } from "./wikiSlice";
import styles from "./WikiRef.module.css";

export interface WikiRefProps {
  /** The reference as the text said it, `@wiki:<scope>/<path>` or `@wiki:wp-<id>`. */
  readonly reference: string;
}

/** A `@wiki:` reference as a chip that opens its page in the Wiki section (design.md Conversation references). */
export const WikiRef = ({ reference }: WikiRefProps): JSX.Element => {
  const dispatch = useAppDispatch();
  return (
    <button type="button" className={styles.link} title={reference} onClick={() => void dispatch(openReference(reference))}>
      {reference}
    </button>
  );
};
