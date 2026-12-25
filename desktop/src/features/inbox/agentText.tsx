import { Fragment, type JSX, type MouseEvent } from "react";
import { api } from "../../api";
import { useAppDispatch } from "../../store";
import { noticeShown } from "../ui/uiSlice";
import styles from "./Inbox.module.css";

/** Controls and the characters that reorder or hide text, which would show something other than what is there. */
const hidden = /[\u0000-\u0008\u000B-\u001F\u007F-\u009F\u061C\u200B\u200E\u200F\u202A-\u202E\u2060-\u2064\u2066-\u2069\uFEFF]/g;

/** Text from an agent, with each hidden character named, as in U+202E. */
export const plainText = (text: string): string =>
  text
    .replace(/\r\n/g, "\n")
    .replace(hidden, (c) => `U+${c.charCodeAt(0).toString(16).toUpperCase().padStart(4, "0")}`);

/** An http or https address, without the punctuation that ends the sentence around it. */
const address = /(https?:\/\/[^\s<>"'`]*[^\s<>"'`.,;:!?)\]}])/g;

const openLink = (event: MouseEvent<HTMLAnchorElement>, href: string, failed: () => void): void => {
  event.preventDefault();
  api.openExternal(href).catch(failed);
};

/** An agent's text as text: only http and https addresses are links. */
export const WebLinkedText = ({ text }: { readonly text: string }): JSX.Element => {
  const dispatch = useAppDispatch();
  const failed = (): void => void dispatch(noticeShown({ severity: "error", message: "Couldn't open the link" }));
  // split keeps the captured addresses, at the odd positions. An address with hidden characters stays text.
  return (
    <p className={styles.text}>
      {text.split(address).map((part, index) =>
        index % 2 === 1 && plainText(part) === part ? (
          <a key={index} href={part} rel="noreferrer" target="_blank" onClick={(event) => openLink(event, part, failed)}>
            {part}
          </a>
        ) : (
          <Fragment key={index}>{plainText(part)}</Fragment>
        ),
      )}
    </p>
  );
};
