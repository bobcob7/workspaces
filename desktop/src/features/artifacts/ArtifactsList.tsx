import type { ClipboardEvent, DragEvent, JSX } from "react";
import { useCallback, useEffect, useState } from "react";
import { Alert, Button, LinearProgress } from "@mui/material";
import type { ArtifactSummary } from "../../api";
import { age, formatSize } from "../../format";
import { useAppDispatch, useAppSelector } from "../../store";
import { ChipButton } from "../../ui/ChipButton";
import { EmptyState } from "../../ui/EmptyState";
import { ErrorState } from "../../ui/ErrorState";
import { DocumentIcon, ImageIcon, TextIcon, UploadIcon } from "../../ui/icons";
import { List, ListRow } from "../../ui/List";
import { ListSkeleton } from "../../ui/ListSkeleton";
import { SearchField } from "../../ui/SearchField";
import {
  artifactFilterChosen,
  artifactSearchChanged,
  artifactSelected,
  loadArtifacts,
  uploadArtifacts,
  type ArtifactFilter,
} from "./artifactsSlice";
import { openArtifactPicker } from "./ArtifactsActions";
import styles from "./ArtifactsList.module.css";
import { imagesFromClipboard } from "./upload";

const artifactsPollInterval = 10_000;

const filters: readonly { readonly value: ArtifactFilter; readonly label: string; readonly icon?: JSX.Element }[] = [
  { value: "all", label: "All" },
  { value: "image", label: "Images", icon: <ImageIcon /> },
  { value: "markdown", label: "Documents", icon: <DocumentIcon /> },
  { value: "text", label: "Text", icon: <TextIcon /> },
];

const matchesSearch = (item: ArtifactSummary, needle: string): boolean =>
  needle === "" || item.name.toLowerCase().includes(needle) || (item.title ?? "").toLowerCase().includes(needle);

/** The artifacts the kind filter and the search keep, in the order ws lists them. */
export const visibleArtifacts = (
  items: readonly ArtifactSummary[],
  filter: ArtifactFilter,
  search: string,
): readonly ArtifactSummary[] => {
  const needle = search.trim().toLowerCase();
  return items.filter((item) => (filter === "all" || item.kind === filter) && matchesSearch(item, needle));
};

const kindLabel = (item: ArtifactSummary): string => (item.kind === "markdown" ? "Document" : item.kind === "image" ? "Image" : "Text");

const KindIcon = ({ kind }: { readonly kind: ArtifactSummary["kind"] }): JSX.Element =>
  kind === "image" ? <ImageIcon /> : kind === "markdown" ? <DocumentIcon /> : <TextIcon />;

const creatorText = (item: ArtifactSummary): string => (item.createdBy.kind === "person" ? "you" : (item.createdBy.workspace ?? ""));

const threadText = (item: ArtifactSummary): string => {
  const parts = [`${item.threads.open} open`, `${item.threads.detached} detached`];
  return item.threads.open + item.threads.detached === 0 ? "" : parts.join(" · ");
};

const metaText = (item: ArtifactSummary): string =>
  [kindLabel(item), formatSize(item.size), item.latest > 1 ? `r${item.latest}` : "", threadText(item), age(item.updatedAt)]
    .filter((part) => part !== "")
    .join(" · ");

const isFileDrag = (event: DragEvent): boolean => Array.from(event.dataTransfer.types).includes("Files");

/** Artifacts in the section: kind filters, search, uploads by drop or paste, and one row each. */
export const ArtifactsList = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const items = useAppSelector((s) => s.artifacts.items);
  const filter = useAppSelector((s) => s.artifacts.filter);
  const search = useAppSelector((s) => s.artifacts.search);
  const selected = useAppSelector((s) => s.artifacts.selected);
  const uploads = useAppSelector((s) => s.artifacts.uploads);
  const uploadError = useAppSelector((s) => s.artifacts.uploadError);
  const error = useAppSelector((s) => s.artifacts.error);
  const loading = useAppSelector((s) => s.artifacts.loading);
  const [dragging, setDragging] = useState(false);
  const shown = visibleArtifacts(items, filter, search);
  const firstLoad = loading && items.length === 0;
  const onSearch = useCallback((value: string) => dispatch(artifactSearchChanged(value)), [dispatch]);

  useEffect(() => {
    void dispatch(loadArtifacts());
    const timer = window.setInterval(() => void dispatch(loadArtifacts()), artifactsPollInterval);
    return () => window.clearInterval(timer);
  }, [dispatch]);

  // Pasting uploads only while focus is inside this list (A98): the paste event bubbles from the focused control.
  const onPaste = (event: ClipboardEvent<HTMLDivElement>): void => {
    const images = imagesFromClipboard(event.nativeEvent);
    if (images.length === 0) {
      return;
    }
    event.preventDefault();
    void dispatch(uploadArtifacts(images));
  };

  const onDrop = (event: DragEvent): void => {
    event.preventDefault();
    setDragging(false);
    const files = Array.from(event.dataTransfer.files);
    if (files.length > 0) {
      void dispatch(uploadArtifacts(files));
    }
  };

  const onDropHint = (): JSX.Element => (
    <div className={dragging ? `${styles.dropZone} ${styles.dropActive}` : styles.dropZone} role="note">
      <UploadIcon />
      <span>Drop files here, or paste an image</span>
    </div>
  );

  const body = (): JSX.Element | null => {
    if (firstLoad) {
      return <ListSkeleton label="Loading artifacts" />;
    }
    if (shown.length > 0) {
      return (
        <div className={styles.list}>
          <List
            label="Artifacts"
            items={shown}
            getKey={(item) => item.id}
            selectedKey={selected}
            onSelect={(id) => dispatch(artifactSelected(id))}
            renderItem={(item) => (
              <ListRow
                leading={<KindIcon kind={item.kind} />}
                primary={item.title ?? item.name}
                secondary={metaText(item)}
                meta={creatorText(item)}
              />
            )}
          />
        </div>
      );
    }
    if (error !== null) {
      return null;
    }
    if (items.length === 0) {
      return (
        <EmptyState
          title="No artifacts yet"
          action={
            <Button size="small" variant="contained" onClick={openArtifactPicker}>
              Upload…
            </Button>
          }
        >
          Upload a file, drop one here, or paste an image.
        </EmptyState>
      );
    }
    return <EmptyState title="No artifacts match">Try another search or kind.</EmptyState>;
  };

  return (
    <div
      className={styles.root}
      onPaste={onPaste}
      onDragEnter={(event) => isFileDrag(event) && setDragging(true)}
      onDragOver={(event) => isFileDrag(event) && event.preventDefault()}
      onDragLeave={(event) => {
        if (!event.currentTarget.contains(event.relatedTarget as Node | null)) {
          setDragging(false);
        }
      }}
      onDrop={onDrop}
    >
      <div className={styles.controls}>
        <div className={styles.chips} role="group" aria-label="Kind">
          {filters.map((chip) => (
            <ChipButton
              key={chip.value}
              pressed={chip.value === filter}
              icon={chip.icon}
              onClick={() => dispatch(artifactFilterChosen(chip.value))}
            >
              {chip.label}
            </ChipButton>
          ))}
        </div>
        <SearchField label="Search artifacts" value={search} onChange={onSearch} slashFocus />
      </div>
      {onDropHint()}
      {error !== null && (
        <ErrorState
          title="Couldn't load artifacts"
          detail={error.message}
          retrying={loading}
          onRetry={() => void dispatch(loadArtifacts())}
        />
      )}
      {uploadError !== null && (
        <Alert severity="error" className={styles.alert}>
          {uploadError}
        </Alert>
      )}
      {uploads.map((upload, index) => (
        <div key={`${upload.name}-${index}`} className={styles.upload} role="status">
          <span>{`Uploading ${upload.name}…`}</span>
          {/* Determinate: the share of this upload's batch that has settled, since each file is one request. */}
          <LinearProgress
            variant="determinate"
            value={(upload.done / upload.total) * 100}
            aria-label={`Uploading ${upload.name}`}
          />
        </div>
      ))}
      {body()}
    </div>
  );
};
