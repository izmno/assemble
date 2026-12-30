import { describe, expect, it } from "vitest";
import {
  documentHeaderAttribution,
  historySubmissionText,
  versionAttribution,
} from "./version-attribution";

const agent = { id: "7a10", name: "Proposal writer" };
const account = "ada";

function fallback(name: string) {
  return name.trim() === "" ? "Someone" : name;
}

describe("version attribution", () => {
  it("WEB-VER-01 names the agent and account on the document header", () => {
    expect(versionAttribution(agent, account)).toBe("Proposal writer, for ada");
    expect(documentHeaderAttribution(agent, account)).toBe(
      "Submitted by Proposal writer, for ada",
    );
  });

  it("WEB-VER-01 omits the account when createdBy is empty", () => {
    expect(documentHeaderAttribution(agent, "")).toBe(
      "Submitted by Proposal writer",
    );
    expect(documentHeaderAttribution(agent, "   ")).toBe(
      "Submitted by Proposal writer",
    );
  });

  it("WEB-VER-02 names the agent and account on a history submission", () => {
    expect(
      historySubmissionText(
        { version: 2, createdBy: account, agent },
        "Change proposal",
        fallback,
      ),
    ).toBe("Proposal writer submitted v2 at Change proposal, for ada");
  });

  it("WEB-VER-02 omits the account on history when createdBy is empty", () => {
    expect(
      historySubmissionText(
        { version: 2, createdBy: "", agent },
        "Change proposal",
        fallback,
      ),
    ).toBe("Proposal writer submitted v2 at Change proposal");
  });

  it("WEB-VER-03 falls back to createdBy when agent is null or absent", () => {
    expect(documentHeaderAttribution(null, account)).toBe(null);
    expect(documentHeaderAttribution(undefined, account)).toBe(null);
    expect(
      historySubmissionText(
        { version: 1, createdBy: account, agent: null },
        "Change proposal",
        fallback,
      ),
    ).toBe("ada submitted v1 at Change proposal");
    expect(
      historySubmissionText(
        { version: 1, createdBy: account },
        "Change proposal",
        fallback,
      ),
    ).toBe("ada submitted v1 at Change proposal");
    expect(
      historySubmissionText(
        { version: 1, createdBy: "", agent: null },
        "Change proposal",
        fallback,
      ),
    ).toBe("Someone submitted v1 at Change proposal");
  });
});
