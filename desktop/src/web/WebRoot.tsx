import { useEffect, useState, type JSX, type ReactNode } from "react";
import { Spinner } from "../ui/Spinner";
import { transport } from "../transport";
import { getSession } from "./session";
import { LoginPage } from "./LoginPage";
import { showInPage, type PushPayload } from "./push";
import styles from "./WebRoot.module.css";

type Phase = "loading" | "anonymous" | "authenticated";

/** Shows the login page until the server says the browser is signed in. */
export const WebRoot = ({ children }: { readonly children: ReactNode }): JSX.Element => {
  const [phase, setPhase] = useState<Phase>("loading");
  // Set when a call reports the session has ended, so the login page can say so (A44).
  const [sessionEnded, setSessionEnded] = useState(false);
  useEffect(() => {
    if (phase !== "authenticated") {
      return undefined;
    }
    const unlisten = transport().listen<PushPayload>("notify", (payload) => void showInPage(payload));
    return () => void unlisten.then((stop) => stop());
  }, [phase]);
  useEffect(() => {
    let active = true;
    const decide = (authenticated: boolean): void => {
      if (active) {
        setPhase(authenticated ? "authenticated" : "anonymous");
      }
    };
    getSession().then(
      (session) => decide(session.authenticated),
      () => decide(false),
    );
    const expired = (): void => {
      if (active) {
        setSessionEnded(true);
      }
      decide(false);
    };
    window.addEventListener("ws-online:unauthenticated", expired);
    return () => {
      active = false;
      window.removeEventListener("ws-online:unauthenticated", expired);
    };
  }, []);
  if (phase === "loading") {
    return (
      <div className={styles.loading}>
        <Spinner size={24} label="Loading Workspaces" delay={0} />
      </div>
    );
  }
  if (phase === "anonymous") {
    return (
      <LoginPage
        sessionEnded={sessionEnded}
        onLoggedIn={() => {
          setSessionEnded(false);
          setPhase("authenticated");
        }}
      />
    );
  }
  return <>{children}</>;
};
