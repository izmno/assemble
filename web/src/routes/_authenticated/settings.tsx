import { createFileRoute } from "@tanstack/react-router";
import { ApiKeysCard } from "@/components/api-keys-card";
import { McpSessionsCard } from "@/components/mcp-sessions-card";
import { ProfileForm } from "@/components/profile-form";
import { useMe } from "@/lib/api/me";

export const Route = createFileRoute("/_authenticated/settings")({
  staticData: { title: "Settings" },
  component: SettingsPage,
});

function SettingsPage() {
  const { user } = Route.useRouteContext();
  const me = useMe();
  const current = me.data === undefined ? user : me.data;
  if (!current) return null;

  return (
    <div className="mx-auto flex w-full max-w-2xl flex-col gap-6">
      <div>
        <h1 className="text-2xl font-medium tracking-tight">Settings</h1>
        <p className="mt-1 text-sm text-muted-foreground">
          Account details for this factory.
        </p>
      </div>
      <ProfileForm user={current} />
      <ApiKeysCard />
      <McpSessionsCard />
    </div>
  );
}
