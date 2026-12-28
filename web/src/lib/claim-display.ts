export type ClaimAgent = {
  id: string;
  name: string;
};

export type NamedClaim = {
  by: string;
  agent?: ClaimAgent | null;
};

export function namedClaimAgent(
  agent: ClaimAgent | null | undefined,
): ClaimAgent | null {
  if (!agent) return null;
  if (agent.name.trim() === "") return null;
  return agent;
}

export function claimAccountName(by: string): string {
  return by.trim();
}

export function claimDisplayName(claim: NamedClaim): string {
  const agent = namedClaimAgent(claim.agent);
  if (agent) return agent.name;
  return claim.by;
}

export function claimAccountHint(claim: NamedClaim): string | null {
  const agent = namedClaimAgent(claim.agent);
  if (!agent) return null;
  const account = claimAccountName(claim.by);
  if (account === "") return agent.name;
  return `${agent.name}, for ${account}`;
}

export function lineClaimLabel(entry: NamedClaim & { itemNumber: number }) {
  const agent = namedClaimAgent(entry.agent);
  const name = agent
    ? agent.name
    : claimAccountName(entry.by) === ""
      ? "Someone"
      : entry.by;
  return `${name} on #${entry.itemNumber}`;
}

export function lineClaimAccessibleName(
  entry: NamedClaim & { itemNumber: number },
) {
  const visible = lineClaimLabel(entry);
  const agent = namedClaimAgent(entry.agent);
  if (!agent) return visible;
  const account = claimAccountName(entry.by);
  if (account === "") return visible;
  return `${visible}, for ${account}`;
}
