import type { JSX } from "react";
import { ChipButton } from "../../ui/ChipButton";
import { WikiIcon } from "../../ui/icons";
import { useAppDispatch } from "../../store";
import { openReference } from "./wikiSlice";

export interface WikiRefProps {
  /** The reference as the text said it, `@wiki:<scope>/<path>` or `@wiki:wp-<id>`. */
  readonly reference: string;
}

/** A `@wiki:` reference as a chip that opens its page in the Wiki section (design.md Conversation references). */
export const WikiRef = ({ reference }: WikiRefProps): JSX.Element => {
  const dispatch = useAppDispatch();
  return (
    <ChipButton icon={<WikiIcon />} onClick={() => void dispatch(openReference(reference))}>
      {reference}
    </ChipButton>
  );
};
