import { describe, expect, it } from "vitest";
import {
  claimAccountHint,
  claimDisplayName,
  lineClaimAccessibleName,
  lineClaimLabel,
  namedClaimAgent,
} from "./claim-display";

const agent = { id: "7a10", name: "Proposal writer" };
const account = "izmno"; // pragma: allowlist secret

describe("claim display", () => {
  it("uses the agent name when the claim names an agent", () => {
    expect(namedClaimAgent(agent)).toEqual(agent);
    expect(claimDisplayName({ by: account, agent })).toBe("Proposal writer");
    expect(lineClaimLabel({ by: account, agent, itemNumber: 42 })).toBe(
      "Proposal writer on #42",
    );
  });

  it("falls back to the account when the agent is missing or null", () => {
    expect(claimDisplayName({ by: account })).toBe(account);
    expect(claimDisplayName({ by: account, agent: null })).toBe(account);
    expect(lineClaimLabel({ by: account, itemNumber: 43 })).toBe(
      `${account} on #43`,
    );
    expect(lineClaimLabel({ by: "   ", itemNumber: 12 })).toBe(
      "Someone on #12",
    );
  });

  it("builds hover text and the Line screen-reader label", () => {
    expect(claimAccountHint({ by: account, agent })).toBe(
      `Proposal writer, for ${account}`,
    );
    expect(
      lineClaimAccessibleName({ by: account, agent, itemNumber: 42 }),
    ).toBe(`Proposal writer on #42, for ${account}`);
    expect(claimAccountHint({ by: "", agent })).toBe("Proposal writer");
    expect(claimAccountHint({ by: "   ", agent })).toBe("Proposal writer");
    expect(lineClaimAccessibleName({ by: "", agent, itemNumber: 42 })).toBe(
      "Proposal writer on #42",
    );
    expect(claimAccountHint({ by: account, agent: null })).toBeNull();
  });
});
