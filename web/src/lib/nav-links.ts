import {
  ClipboardCheckIcon,
  Columns3Icon,
  FolderKanbanIcon,
  ListIcon,
  SettingsIcon,
  WaypointsIcon,
} from "lucide-react";

export const navLinks = [
  { to: "/review", label: "Review", icon: ClipboardCheckIcon },
  { to: "/line", label: "Line", icon: WaypointsIcon },
  { to: "/board", label: "Board", icon: Columns3Icon },
  { to: "/items", label: "Items", icon: ListIcon },
  { to: "/projects", label: "Projects", icon: FolderKanbanIcon },
  { to: "/settings", label: "Settings", icon: SettingsIcon },
] as const;
