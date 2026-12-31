import {
  BookOpen,
  CalendarClock,
  ClipboardCheck,
  FileSpreadsheet,
  FolderKanban,
  GraduationCap,
  Home,
  ScrollText,
  Settings,
  User,
  Users,
} from "lucide-react";
import type { ComponentType } from "react";
import type { CurrentPersonResponse, Role } from "@/api/client";
import {
  canInspectAllSessions,
  canManageAcademic,
  canReadAuditLogs,
  canViewSubjects,
} from "@/auth/roles";

type NavSectionId = "overview" | "academics" | "operations" | "footer";

export interface WorkspaceNavItem {
  id: string;
  to: string;
  label: string;
  icon: ComponentType<{ className?: string; "aria-hidden"?: boolean }>;
  section: NavSectionId;
  end?: boolean;
  shortcut?: string;
}

export interface WorkspaceNavGroup {
  id: NavSectionId;
  heading?: string;
  items: WorkspaceNavItem[];
}

const ROLE_LABELS: Record<Role, string> = {
  MANAGEMENT: "Management",
  ADMIN: "Admin",
  FACULTY: "Faculty",
  GUEST_INSTRUCTOR: "Guest Instructor",
  STUDENT: "Student",
};

/** Human-readable display label for a workspace role. */
export function formatRoleLabel(role: Role): string {
  return ROLE_LABELS[role] ?? role;
}

/** Extracts up to 2 uppercase initials from a person's display name. */
export function getInitials(name: string): string {
  const parts = name.trim().split(/\s+/).filter(Boolean);
  if (parts.length === 0) {
    return "?";
  }
  if (parts.length === 1) {
    return (parts[0] ?? "?").slice(0, 2).toUpperCase();
  }
  const first = parts[0]?.[0] ?? "";
  const last = parts[parts.length - 1]?.[0] ?? "";
  return `${first}${last}`.toUpperCase();
}

/** Single role-filtered navigation definition shared by Sidebar and CommandPalette. */
export function buildWorkspaceNavItems(
  person: CurrentPersonResponse,
): WorkspaceNavItem[] {
  const role = person.active_role;
  const items: WorkspaceNavItem[] = [
    {
      id: "nav-home",
      to: "/",
      label: "Home",
      icon: Home,
      section: "overview",
      end: true,
      shortcut: "G H",
    },
  ];

  if (role === "STUDENT") {
    items.push(
      {
        id: "nav-sessions",
        to: "/sessions",
        label: "Sessions",
        icon: CalendarClock,
        section: "academics",
        shortcut: "G S",
      },
      {
        id: "nav-attendance",
        to: "/attendance",
        label: "Attendance",
        icon: ClipboardCheck,
        section: "academics",
        end: true,
        shortcut: "G A",
      },
      {
        id: "nav-groups",
        to: "/groups",
        label: "Academic Cohort",
        icon: GraduationCap,
        section: "academics",
        shortcut: "G G",
      },
      {
        id: "nav-subjects",
        to: "/subjects",
        label: "Subjects",
        icon: BookOpen,
        section: "academics",
      },
      {
        id: "nav-special-groups",
        to: "/special-groups",
        label: "Special Groups",
        icon: FolderKanban,
        section: "academics",
      },
    );
  } else if (canManageAcademic(role)) {
    items.push(
      {
        id: "nav-groups",
        to: "/groups",
        label: "Academic Groups",
        icon: GraduationCap,
        section: "academics",
        shortcut: "G G",
      },
      {
        id: "nav-special-groups",
        to: "/special-groups",
        label: "Special Groups",
        icon: FolderKanban,
        section: "academics",
      },
      {
        id: "nav-subjects",
        to: "/subjects",
        label: "Subjects",
        icon: BookOpen,
        section: "academics",
      },
    );
    if (canInspectAllSessions(role)) {
      items.push({
        id: "nav-sessions",
        to: "/sessions",
        label: "Sessions",
        icon: CalendarClock,
        section: "academics",
        shortcut: "G S",
      });
    }
    items.push({
      id: "nav-imports",
      to: "/imports",
      label: "Bulk Imports",
      icon: FileSpreadsheet,
      section: "operations",
      end: true,
    });
  } else {
    items.push(
      {
        id: "nav-sessions",
        to: "/sessions",
        label: "My Sessions",
        icon: CalendarClock,
        section: "academics",
        shortcut: "G S",
      },
      {
        id: "nav-groups",
        to: "/groups",
        label: "Academic Groups",
        icon: GraduationCap,
        section: "academics",
        shortcut: "G G",
      },
      {
        id: "nav-special-groups",
        to: "/special-groups",
        label: "Special Groups",
        icon: FolderKanban,
        section: "academics",
      },
    );
    if (canViewSubjects(role)) {
      items.push({
        id: "nav-subjects",
        to: "/subjects",
        label: "Subjects",
        icon: BookOpen,
        section: "academics",
      });
    }
  }

  if (role !== "STUDENT") {
    items.push({
      id: "nav-people",
      to: "/people",
      label: "People",
      icon: Users,
      section: "operations",
      end: true,
      shortcut: "G P",
    });
  }

  if (canReadAuditLogs(role)) {
    items.push({
      id: "nav-audit-logs",
      to: "/audit-logs",
      label: "Audit Logs",
      icon: ScrollText,
      section: "operations",
      end: true,
    });
  }

  items.push(
    {
      id: "nav-profile",
      to: `/persons/${person.id}`,
      label: "My Profile",
      icon: User,
      section: "footer",
      end: true,
    },
    {
      id: "nav-settings",
      to: "/settings",
      label: "Settings",
      icon: Settings,
      section: "footer",
      end: true,
    },
  );
  return items;
}

/** Role-aware grouped navigation sections for the Sidebar mental model. */
export function buildGroupedWorkspaceNav(person: CurrentPersonResponse): {
  primaryGroups: WorkspaceNavGroup[];
  footerItems: WorkspaceNavItem[];
} {
  const all = buildWorkspaceNavItems(person);
  const role = person.active_role;
  const academicHeading =
    role === "STUDENT"
      ? "Learning"
      : canManageAcademic(role)
        ? "Academics"
        : "Teaching";
  const operationsHeading = canManageAcademic(role)
    ? "Administration"
    : "Directory";

  const overview = all.filter((item) => item.section === "overview");
  const academics = all.filter((item) => item.section === "academics");
  const operations = all.filter((item) => item.section === "operations");
  const footerItems = all.filter((item) => item.section === "footer");

  const primaryGroups: WorkspaceNavGroup[] = [];
  if (overview.length > 0) {
    primaryGroups.push({ id: "overview", items: overview });
  }
  if (academics.length > 0) {
    primaryGroups.push({
      id: "academics",
      heading: academicHeading,
      items: academics,
    });
  }
  if (operations.length > 0) {
    primaryGroups.push({
      id: "operations",
      heading: operationsHeading,
      items: operations,
    });
  }

  return { primaryGroups, footerItems };
}
