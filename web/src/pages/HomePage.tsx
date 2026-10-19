import { ArrowRight } from "lucide-react";
import { Link } from "react-router-dom";
import { useAuth } from "../auth/AuthProvider";
import { canManagePeople } from "../auth/roles";

interface QuickLink {
  to: string;
  label: string;
  description: string;
}

/** Institutional launchpad displaying greeting, active role, and role-scoped Slice 1 routes. */
export function HomePage() {
  const { person } = useAuth();

  if (!person) {
    return null;
  }

  const quickLinks: QuickLink[] = [
    {
      to: `/persons/${person.id}`,
      label: "My Profile",
      description:
        "View your identity record, group memberships, and session activity.",
    },
    {
      to: "/people",
      label: "People",
      description:
        "Search the institutional directory and open person dashboards.",
    },
  ];

  if (canManagePeople(person.active_role)) {
    quickLinks.push({
      to: "/manage/people",
      label: "Manage People",
      description: "Create accounts, grant or revoke roles, and manage access.",
    });
  }

  quickLinks.push({
    to: "/settings",
    label: "Settings",
    description: person.has_password
      ? "Change your account password."
      : "Set an optional password for your account.",
  });

  return (
    <div className="space-y-6">
      <header className="flex flex-wrap items-center justify-between gap-4 border-b border-border-hairline pb-4">
        <div className="flex flex-wrap items-center gap-3">
          <h1 className="text-2xl font-semibold tracking-tight text-ink-strong">
            Welcome, {person.name}
          </h1>
          <span className="inline-flex items-center rounded-xs border border-border-hairline bg-surface-muted px-2.5 py-0.5 text-xs font-medium text-ink-strong">
            {person.active_role}
          </span>
        </div>

        <Link
          to={`/persons/${person.id}`}
          className="inline-flex h-9 items-center gap-1.5 rounded-sm border border-border-control bg-surface px-3 text-sm font-medium text-ink-strong hover:bg-surface-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
        >
          <span>View profile</span>
          <ArrowRight className="h-4 w-4" aria-hidden="true" />
        </Link>
      </header>

      <section aria-labelledby="workspace-links-heading" className="space-y-3">
        <h2
          id="workspace-links-heading"
          className="text-lg font-semibold text-ink-strong"
        >
          Workspace
        </h2>

        <div className="overflow-hidden rounded-md border border-border-hairline bg-surface divide-y divide-border-hairline">
          {quickLinks.map((item) => (
            <Link
              key={item.to}
              to={item.to}
              className="flex items-center justify-between gap-4 px-5 py-4 hover:bg-surface-muted transition-colors duration-150 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            >
              <div className="min-w-0 space-y-0.5">
                <p className="text-sm font-semibold text-primary">
                  {item.label}
                </p>
                <p className="text-sm text-ink-muted">{item.description}</p>
              </div>
              <ArrowRight
                className="h-4 w-4 shrink-0 text-ink-muted"
                aria-hidden="true"
              />
            </Link>
          ))}
        </div>
      </section>
    </div>
  );
}
