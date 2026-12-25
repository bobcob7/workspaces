import { Button, Typography } from "@mui/material";
import { type JSX } from "react";
import { shallowEqual } from "react-redux";
import { useAppDispatch, useAppSelector } from "../../store";
import { Banner } from "../../ui/Banner";
import { plainText } from "../inbox/agentText";
import { blockedFor, itemOpened, waitingFor } from "../inbox/inboxSlice";

export interface WaitingBannerProps {
  readonly workspaceId: string;
}

/** An agent's open questions and blocked actions, above its terminal and conversation (feedback.md, "An agent has an open question"). */
export const WaitingBanner = ({ workspaceId }: WaitingBannerProps): JSX.Element | null => {
  const dispatch = useAppDispatch();
  // Open questions only, so the banner goes as soon as the feed closes the question. Quiet items count too.
  const open = useAppSelector((s) => waitingFor(s.inbox.items, workspaceId), shallowEqual);
  const blocked = useAppSelector((s) => blockedFor(s.inbox.items, workspaceId), shallowEqual);
  const oldest = open[0];
  const newest = blocked[0];
  return (
    <>
      {newest !== undefined && (
        <Banner
          severity="warning"
          action={
            <Button size="small" onClick={() => dispatch(itemOpened(newest.id))}>
              Review
            </Button>
          }
        >
          <strong>
            {blocked.length > 1 ? `Claude Code blocked an action (${blocked.length})` : "Claude Code blocked an action"}
          </strong>
        </Banner>
      )}
      {oldest !== undefined && (
        <Banner
          severity="warning"
          action={
            <Button size="small" onClick={() => dispatch(itemOpened(oldest.id))}>
              Answer
            </Button>
          }
        >
          <strong>{open.length > 1 ? `Waiting for answer (${open.length})` : "Waiting for answer"}</strong>{" "}
          <Typography component="span" noWrap>
            {plainText(oldest.title)}
          </Typography>
        </Banner>
      )}
    </>
  );
};
