import type { Artifact } from "@/lib/api/types";

export type VersionAgent = NonNullable<Artifact["agent"]>;

export function versionAgentName(
  agent: VersionAgent | null | undefined,
): string | null {
  const name = agent?.name.trim() ?? "";
  return name === "" ? null : name;
}

export function versionAccountName(
  createdBy: string | null | undefined,
): string | null {
  const account = createdBy?.trim() ?? "";
  return account === "" ? null : account;
}

// Version attribution is "<agent.name>, for <createdBy>" when the version
// names an agent. An empty account omits the "for" clause. A missing agent
// leaves the caller on the baseline createdBy display.
export function versionAttribution(
  agent: VersionAgent | null | undefined,
  createdBy: string | null | undefined,
): string | null {
  const name = versionAgentName(agent);
  if (!name) return null;
  const account = versionAccountName(createdBy);
  return account ? `${name}, for ${account}` : name;
}

export function documentHeaderAttribution(
  agent: VersionAgent | null | undefined,
  createdBy: string | null | undefined,
): string | null {
  const attribution = versionAttribution(agent, createdBy);
  return attribution ? `Submitted by ${attribution}` : null;
}

export function historySubmitter(
  agent: VersionAgent | null | undefined,
  createdBy: string,
  fallback: (name: string) => string,
): string {
  return versionAgentName(agent) ?? fallback(createdBy);
}

export function historySubmissionText(
  row: {
    version: number;
    createdBy: string;
    agent?: VersionAgent | null;
  },
  station: string,
  fallback: (name: string) => string,
): string {
  const who = historySubmitter(row.agent, row.createdBy, fallback);
  const submitted = `${who} submitted v${row.version} at ${station}`;
  if (!versionAgentName(row.agent)) return submitted;
  const account = versionAccountName(row.createdBy);
  return account ? `${submitted}, for ${account}` : submitted;
}
