import { Button } from "@mui/material";
import { useRef, type ChangeEvent, type JSX } from "react";
import { useAppDispatch } from "../../store";
import { uploadArtifacts } from "./artifactsSlice";
import styles from "./ArtifactsActions.module.css";

/** The file types the picker offers; the same list the drop zone takes. */
export const artifactAccept =
  ".png,.jpg,.jpeg,.gif,.webp,.svg,.md,.markdown,.txt,.log,.json,.diff,.patch,.csv,.yaml,.yml,image/*";

/** The id of the section's file picker, so the empty list's Upload button can open the same picker. */
export const artifactPickerId = "artifacts-file-picker";

/** Opens the section's file picker. Does nothing when the top bar's Upload button is not mounted. */
export const openArtifactPicker = (): void => {
  document.getElementById(artifactPickerId)?.click();
};

/** The Artifacts section's top-bar actions: Upload…, which opens the file picker. */
export const ArtifactsActions = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const input = useRef<HTMLInputElement>(null);
  const onChange = (event: ChangeEvent<HTMLInputElement>): void => {
    const files = Array.from(event.target.files ?? []);
    event.target.value = "";
    if (files.length > 0) {
      void dispatch(uploadArtifacts(files));
    }
  };
  return (
    <>
      <Button size="small" variant="contained" className={styles.upload} onClick={openArtifactPicker}>
        Upload…
      </Button>
      <input
        ref={input}
        id={artifactPickerId}
        type="file"
        multiple
        accept={artifactAccept}
        hidden
        onChange={onChange}
      />
    </>
  );
};
