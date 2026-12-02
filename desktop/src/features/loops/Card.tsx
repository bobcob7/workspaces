import { useId, type JSX, type ReactNode } from "react";
import { Card as UiCard } from "../../ui/Card";
import styles from "./LoopsPane.module.css";

/** A titled card in the detail view. The region is named by its heading, so screen readers can list it. */
export const Card = ({ title, children }: { readonly title: string; readonly children: ReactNode }): JSX.Element => {
  const id = useId();
  return (
    <section aria-labelledby={id}>
      <UiCard as="div" title={<span id={id}>{title}</span>}>
        {children}
      </UiCard>
    </section>
  );
};

/** A labelled, monospace, scrollable block of text. */
export const CodeBlock = ({ label, text }: { readonly label: string; readonly text: string }): JSX.Element => (
  <pre className={styles.code} aria-label={label} tabIndex={0}>
    {text}
  </pre>
);
