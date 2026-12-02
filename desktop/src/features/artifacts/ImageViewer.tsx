import { useState, type JSX } from "react";
import { formatSize } from "../../format";
import { SegmentedControl } from "../../ui/SegmentedControl";
import { dataSource } from "./content";
import styles from "./ImageViewer.module.css";

type Zoom = "fit" | "natural";

const zoomOptions = [
  { value: "fit", label: "Fit" },
  { value: "natural", label: "100%" },
] as const;

export interface ImageViewerProps {
  readonly name: string;
  readonly contentType: string;
  readonly size: number;
  readonly dataBase64: string;
  /** Who added the shown revision and when, as the caption ends. */
  readonly byline: string;
}

interface NaturalSize {
  readonly width: number;
  readonly height: number;
}

/** An image artifact, fitted to the pane or shown at 100%. Never inlined as SVG or HTML. */
export const ImageViewer = ({ name, contentType, size, dataBase64, byline }: ImageViewerProps): JSX.Element => {
  const [zoom, setZoom] = useState<Zoom>("fit");
  const fit = zoom === "fit";
  const [natural, setNatural] = useState<NaturalSize | null>(null);
  const [broken, setBroken] = useState(false);
  const caption = [contentType, formatSize(size), natural === null ? "" : `${natural.width}×${natural.height}`, byline]
    .filter((part) => part !== "")
    .join(" · ");
  return (
    <figure className={styles.root}>
      <div className={styles.controls}>
        <SegmentedControl label="Zoom" value={zoom} options={zoomOptions} onChange={setZoom} />
      </div>
      {broken ? (
        <p role="alert">Couldn't display {name}.</p>
      ) : (
        <div className={fit ? styles.frameFit : styles.frameNatural}>
          <img
            className={fit ? styles.imageFit : styles.imageNatural}
            src={dataSource(contentType, dataBase64)}
            alt={name}
            onLoad={(event) =>
              setNatural({ width: event.currentTarget.naturalWidth, height: event.currentTarget.naturalHeight })
            }
            onError={() => setBroken(true)}
          />
        </div>
      )}
      <figcaption className={styles.caption}>{caption}</figcaption>
    </figure>
  );
};
