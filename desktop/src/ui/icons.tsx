/*
 * Outline icons drawn in the Lucide style (https://lucide.dev), ISC licence.
 *
 * ISC License. Portions of Lucide are copyright (c) 2013-2022 Cole Bemis
 * (Feather, MIT). All other portions are copyright (c) Lucide Contributors.
 * Permission to use, copy, modify, and/or distribute this software for any
 * purpose with or without fee is hereby granted, provided that the above
 * copyright notice and this permission notice appear in all copies.
 *
 * The section icons are copied from features/rail/Rail.tsx and stay there
 * until the rail moves (T14).
 */
import type { JSX, ReactNode } from "react";

export type IconProps = { readonly size?: 16 | 20; readonly title?: string };

const makeIcon = (name: string, body: ReactNode) => {
  const Icon = ({ size = 16, title }: IconProps): JSX.Element => (
    <svg
      viewBox="0 0 24 24"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth={1.8}
      strokeLinecap="round"
      strokeLinejoin="round"
      {...(title ? { role: "img", "aria-label": title } : { "aria-hidden": "true" })}
    >
      {body}
    </svg>
  );
  Icon.displayName = name;
  return Icon;
};

export const ChevronRightIcon = makeIcon("ChevronRightIcon", <path d="m9 18 6-6-6-6" />);
export const ChevronDownIcon = makeIcon("ChevronDownIcon", <path d="m6 9 6 6 6-6" />);
export const ChevronUpIcon = makeIcon("ChevronUpIcon", <path d="m18 15-6-6-6 6" />);
export const MoreIcon = makeIcon(
  "MoreIcon",
  <>
    <circle cx="5" cy="12" r="1" />
    <circle cx="12" cy="12" r="1" />
    <circle cx="19" cy="12" r="1" />
  </>,
);
export const CloseIcon = makeIcon("CloseIcon", <><path d="M18 6 6 18" /><path d="m6 6 12 12" /></>);
export const CheckIcon = makeIcon("CheckIcon", <path d="M20 6 9 17l-5-5" />);
export const ArrowUpIcon = makeIcon("ArrowUpIcon", <><path d="m5 12 7-7 7 7" /><path d="M12 19V5" /></>);
export const ArrowDownIcon = makeIcon("ArrowDownIcon", <><path d="M12 5v14" /><path d="m19 12-7 7-7-7" /></>);
export const ArrowLeftIcon = makeIcon("ArrowLeftIcon", <><path d="m12 19-7-7 7-7" /><path d="M19 12H5" /></>);
export const ArrowReturnIcon = makeIcon(
  "ArrowReturnIcon",
  <>
    <path d="m9 10-5 5 5 5" />
    <path d="M20 4v7a4 4 0 0 1-4 4H4" />
  </>,
);
export const InboxIcon = makeIcon(
  "InboxIcon",
  <>
    <path d="M4 13 6.5 5h11L20 13v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1Z" />
    <path d="M4 13h4.5a3.5 3.5 0 0 0 7 0H20" />
  </>,
);
export const PlusIcon = makeIcon("PlusIcon", <><path d="M5 12h14" /><path d="M12 5v14" /></>);
export const SearchIcon = makeIcon("SearchIcon", <><circle cx="11" cy="11" r="8" /><path d="m21 21-4.3-4.3" /></>);
export const FilterIcon = makeIcon(
  "FilterIcon",
  <>
    <path d="M3 6h18" />
    <path d="M7 12h10" />
    <path d="M10 18h4" />
  </>,
);
export const RefreshIcon = makeIcon(
  "RefreshIcon",
  <>
    <path d="M21 12a9 9 0 1 1-2.6-6.4" />
    <path d="M21 4v5h-5" />
  </>,
);
export const CopyIcon = makeIcon(
  "CopyIcon",
  <>
    <rect x="8" y="8" width="14" height="14" rx="2" />
    <path d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2" />
  </>,
);
export const ExternalLinkIcon = makeIcon(
  "ExternalLinkIcon",
  <>
    <path d="M15 3h6v6" />
    <path d="M10 14 21 3" />
    <path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6" />
  </>,
);
export const UploadIcon = makeIcon(
  "UploadIcon",
  <>
    <path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4" />
    <path d="m17 8-5-5-5 5" />
    <path d="M12 3v12" />
  </>,
);
export const AttachIcon = makeIcon(
  "AttachIcon",
  <path d="m21.44 11.05-9.19 9.19a6 6 0 0 1-8.49-8.49l8.57-8.57A4 4 0 1 1 18 8.84l-8.59 8.57a2 2 0 0 1-2.83-2.83l8.49-8.48" />,
);
export const EditIcon = makeIcon(
  "EditIcon",
  <>
    <path d="M12 20h9" />
    <path d="M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4Z" />
  </>,
);
export const TrashIcon = makeIcon(
  "TrashIcon",
  <>
    <path d="M3 6h18" />
    <path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6" />
    <path d="M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2" />
  </>,
);
export const PlayIcon = makeIcon("PlayIcon", <polygon points="6 3 20 12 6 21 6 3" />);
export const PauseIcon = makeIcon(
  "PauseIcon",
  <>
    <rect x="6" y="4" width="4" height="16" rx="1" />
    <rect x="14" y="4" width="4" height="16" rx="1" />
  </>,
);
export const StopIcon = makeIcon("StopIcon", <rect x="5" y="5" width="14" height="14" rx="2" />);
export const TerminalIcon = makeIcon("TerminalIcon", <><path d="m4 17 6-6-6-6" /><path d="M12 19h8" /></>);
export const ChatIcon = makeIcon(
  "ChatIcon",
  <path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z" />,
);
export const EyeIcon = makeIcon(
  "EyeIcon",
  <>
    <path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12Z" />
    <circle cx="12" cy="12" r="3" />
  </>,
);
export const EyeOffIcon = makeIcon(
  "EyeOffIcon",
  <>
    <path d="M9.9 4.2A10.6 10.6 0 0 1 12 4c6.5 0 10 8 10 8a18.5 18.5 0 0 1-2.2 3.2" />
    <path d="M6.6 6.6A18.4 18.4 0 0 0 2 12s3.5 7 10 7a9.7 9.7 0 0 0 5.4-1.6" />
    <path d="M9.9 9.9a3 3 0 0 0 4.2 4.2" />
    <path d="m2 2 20 20" />
  </>,
);
export const BoltIcon = makeIcon("BoltIcon", <path d="M13 2 3 14h9l-1 8 10-12h-9l1-8Z" />);
export const SidebarIcon = makeIcon(
  "SidebarIcon",
  <>
    <rect x="3" y="3" width="18" height="18" rx="2" />
    <path d="M9 3v18" />
  </>,
);
export const InfoIcon = makeIcon(
  "InfoIcon",
  <>
    <circle cx="12" cy="12" r="10" />
    <path d="M12 16v-4" />
    <path d="M12 8h.01" />
  </>,
);
export const SuccessIcon = makeIcon(
  "SuccessIcon",
  <>
    <circle cx="12" cy="12" r="10" />
    <path d="m9 12 2 2 4-4" />
  </>,
);
export const WarningIcon = makeIcon(
  "WarningIcon",
  <>
    <path d="m21.7 17-8-14a2 2 0 0 0-3.4 0l-8 14A2 2 0 0 0 4 20h16a2 2 0 0 0 1.7-3Z" />
    <path d="M12 9v4" />
    <path d="M12 17h.01" />
  </>,
);
export const ErrorIcon = makeIcon(
  "ErrorIcon",
  <>
    <circle cx="12" cy="12" r="10" />
    <path d="m15 9-6 6" />
    <path d="m9 9 6 6" />
  </>,
);
const serverBody = (
  <>
    <rect x="2" y="2" width="20" height="8" rx="2" />
    <rect x="2" y="14" width="20" height="8" rx="2" />
    <path d="M6 6h.01" />
    <path d="M6 18h.01" />
  </>
);
export const EnvironmentIcon = makeIcon("EnvironmentIcon", serverBody);
export const EnvironmentOfflineIcon = makeIcon(
  "EnvironmentOfflineIcon",
  <>
    {serverBody}
    <path d="m2 2 20 20" />
  </>,
);
export const RepoIcon = makeIcon(
  "RepoIcon",
  <path d="M4 20h16a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.7-.9l-.8-1.2A2 2 0 0 0 7.9 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2Z" />,
);
export const ProjectIcon = makeIcon("ProjectIcon", <path d="M12 3 21 12l-9 9-9-9Z" />);
export const LocalIcon = makeIcon(
  "LocalIcon",
  <>
    <path d="M3 11.5 12 4l9 7.5" />
    <path d="M5 10v10h14V10" />
  </>,
);
export const GlobalIcon = makeIcon(
  "GlobalIcon",
  <>
    <circle cx="12" cy="12" r="10" />
    <path d="M2 12h20" />
    <path d="M12 2a15 15 0 0 1 0 20 15 15 0 0 1 0-20" />
  </>,
);
export const ImageIcon = makeIcon(
  "ImageIcon",
  <>
    <rect x="3" y="3" width="18" height="18" rx="2" />
    <circle cx="9" cy="9" r="2" />
    <path d="m21 15-3.1-3.1a2 2 0 0 0-2.8 0L6 21" />
  </>,
);
export const DocumentIcon = makeIcon(
  "DocumentIcon",
  <>
    <path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8Z" />
    <path d="M14 3v5h5" />
  </>,
);
export const TextIcon = makeIcon(
  "TextIcon",
  <>
    <path d="M4 7V4h16v3" />
    <path d="M9 20h6" />
    <path d="M12 4v16" />
  </>,
);
export const KeyboardIcon = makeIcon(
  "KeyboardIcon",
  <>
    <rect x="2" y="6" width="20" height="12" rx="2" />
    <path d="M6 10h.01M10 10h.01M14 10h.01M18 10h.01M7 14h10" />
  </>,
);

// Section icons: copied unchanged from features/rail/Rail.tsx.
export const AgentsIcon = makeIcon(
  "AgentsIcon",
  <>
    <path d="M21 12a8 8 0 0 1-11.6 7.1L4 20l1-4.6A8 8 0 1 1 21 12Z" />
    <path d="M8.5 12h.01M12 12h.01M15.5 12h.01" />
  </>,
);
export const ReposIcon = makeIcon(
  "ReposIcon",
  <>
    <circle cx="6" cy="5" r="2.2" />
    <circle cx="6" cy="19" r="2.2" />
    <circle cx="18" cy="8" r="2.2" />
    <path d="M6 7.2v9.6" />
    <path d="M18 10.2c0 4-6 3.5-11.2 7" />
  </>,
);
export const ReviewsIcon = makeIcon(
  "ReviewsIcon",
  <>
    <circle cx="6" cy="5" r="2.2" />
    <circle cx="6" cy="19" r="2.2" />
    <circle cx="18" cy="19" r="2.2" />
    <path d="M6 7.2v9.6" />
    <path d="M18 16.8V9a3 3 0 0 0-3-3h-4" />
    <path d="M13 3.5 10.5 6 13 8.5" />
  </>,
);
export const LoopsIcon = makeIcon(
  "LoopsIcon",
  <>
    <path d="M20 12a8 8 0 1 1-2.3-5.6" />
    <path d="M20 4v4h-4" />
  </>,
);
export const ArtifactsIcon = makeIcon(
  "ArtifactsIcon",
  <>
    <path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8Z" />
    <path d="M14 3v5h5" />
  </>,
);
export const WikiIcon = makeIcon(
  "WikiIcon",
  <>
    <path d="M4 4.5A2.5 2.5 0 0 1 6.5 2H20v15H6.5A2.5 2.5 0 0 0 4 19.5Z" />
    <path d="M4 19.5V21h16" />
  </>,
);
export const StatsIcon = makeIcon(
  "StatsIcon",
  <>
    <path d="M4 20V11" />
    <path d="M10 20V5" />
    <path d="M16 20v-6" />
    <path d="M21 20H3" />
  </>,
);
export const SettingsIcon = makeIcon(
  "SettingsIcon",
  <>
    <circle cx="12" cy="12" r="3" />
    <path d="M19.4 15a1.7 1.7 0 0 0 .3 1.8l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.8-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1.1-1.5 1.7 1.7 0 0 0-1.8.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.8 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.5-1.1 1.7 1.7 0 0 0-.3-1.8l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.8.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.8-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.8V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1Z" />
  </>,
);

export const iconsByName: Readonly<Record<string, (p: IconProps) => JSX.Element>> = {
  ChevronRightIcon,
  ChevronDownIcon,
  MoreIcon,
  CloseIcon,
  CheckIcon,
  ArrowLeftIcon,
  ArrowReturnIcon,
  PlusIcon,
  SearchIcon,
  FilterIcon,
  RefreshIcon,
  CopyIcon,
  ExternalLinkIcon,
  ChevronUpIcon,
  UploadIcon,
  AttachIcon,
  EditIcon,
  TrashIcon,
  PlayIcon,
  PauseIcon,
  StopIcon,
  TerminalIcon,
  ChatIcon,
  EyeIcon,
  EyeOffIcon,
  BoltIcon,
  SidebarIcon,
  InfoIcon,
  SuccessIcon,
  WarningIcon,
  ErrorIcon,
  EnvironmentIcon,
  EnvironmentOfflineIcon,
  RepoIcon,
  ProjectIcon,
  LocalIcon,
  GlobalIcon,
  ImageIcon,
  DocumentIcon,
  TextIcon,
  KeyboardIcon,
  AgentsIcon,
  ReposIcon,
  ReviewsIcon,
  LoopsIcon,
  ArtifactsIcon,
  WikiIcon,
  StatsIcon,
  SettingsIcon,
};
