import type {
  Agent,
  ApiKey,
  Artifact,
  Item,
  ItemDecision,
  ItemLinkType,
  Line,
  Project,
  ProjectRules,
  SendBackEntry,
  Station,
  StationConfig,
  User,
} from "@/lib/api/types";

export type MockItem = Omit<Item, "createdBy" | "status" | "project"> & {
  status?: string;
  project?: Item["project"];
};

export type MockRevision = {
  savedBy: string | null;
  savedAt: string;
  changed: string[];
  config: StationConfig;
};

export type MockProjectRulesRevision = {
  revision: number;
  savedBy: string | null;
  savedAt: string;
  rules: string;
};

export type MockStoredDocument = {
  id: string;
  version: number;
  typeId: string;
  mediaType: "text/markdown" | "text/html" | "application/pdf";
  content: string;
  sizeBytes: number;
  createdBy: string;
  createdAt: string;
};

export type MockArtifact = {
  version: number;
  stationId: string;
  type: string;
  status: string;
  content: string;
  note: string | null;
  createdBy: string;
  createdAt: string;
  inspections?: Artifact["inspections"];
  agent?: Artifact["agent"];
  artifactId?: string | null;
  artifactVersion?: number | null;
  mediaType?: string | null;
  documentHtml?: string;
  documentPdf?: string;
};

export type MockItemRevision = {
  revision: number;
  title: string;
  description: string | null;
  source: string | null;
  editedBy: string;
  editedAt: string;
};

export type MockMessage = {
  id: string;
  stationId: string | null;
  kind: "comment" | "question" | "answer";
  role: "human" | "builder" | "inspector";
  author: string;
  body: string;
  replyTo: string | null;
  resolved: boolean;
  createdAt: string;
};

export type MockMcpSession = {
  id: string;
  clientName: string;
  clientVersion: string | null;
  connectedAt: string;
  lastActivityAt: string;
};

export type MockSendBack = {
  itemId: string;
  title: string;
  status: SendBackEntry["status"];
  fromStationId: string;
  toStationId: string;
  at: string;
};

export type MockDecision = ItemDecision & { itemId: string };

export type MockLink = {
  itemId: string;
  type: ItemLinkType;
  targetId: string;
  createdAt: string;
};

const SESSION_KEY = "assemble.mock.authenticated";
const USER_KEY = "assemble.mock.user";
const STATIONS_KEY = "assemble.mock.stations";
const LINES_KEY = "assemble.mock.lines";
const CONFIGS_KEY = "assemble.mock.configs";
const HISTORY_KEY = "assemble.mock.history";
const AGENTS_KEY = "assemble.mock.agents";

function createMockUser(): User {
  return {
    id: "7c9e6679-7425-40de-944b-e07fc1f90ae7",
    email: "ada@assemble.dev",
    displayName: "Ada Lovelace",
    avatarUrl: null,
    createdAt: "2026-01-15T09:00:00.000Z",
  };
}

let memoryAuthenticated = false;
let memoryUser = createMockUser();
let memoryStations: Station[] = [];
let memoryLines: Line[] = [];
let memoryConfigs: Record<string, StationConfig> = {};
let memoryHistory: Record<string, MockRevision[]> = {};
let memoryItems: MockItem[] = [];
let memoryPriorStatus: Record<string, string> = {};
let memoryArtifacts: Record<string, MockArtifact[]> = {};
let memoryDocuments: MockStoredDocument[] = [];
let memoryItemRevisions: Record<string, MockItemRevision[]> = {};
let memoryMessages: Record<string, MockMessage[]> = {};
let memoryApiKeys: ApiKey[] = [];
let memoryMcpSessions: MockMcpSession[] = [];
let memorySendBacks: MockSendBack[] = [];
let memoryDecisions: MockDecision[] = [];
let memoryLinks: MockLink[] = [];
let memoryProjects: Project[] = [];
let memoryProjectRules: Record<string, ProjectRules> = {};
let memoryProjectRulesHistory: Record<string, MockProjectRulesRevision[]> = {};
let memoryAgents: Agent[] = [];

function storage(): Storage | undefined {
  return typeof sessionStorage === "undefined" ? undefined : sessionStorage;
}

function readUser(): User {
  const raw = storage()?.getItem(USER_KEY);
  if (!raw) return memoryUser;
  try {
    return JSON.parse(raw) as User;
  } catch {
    return memoryUser;
  }
}

export const db = {
  get authenticated() {
    if (storage()?.getItem(SESSION_KEY) === "1") return true;
    return memoryAuthenticated;
  },
  set authenticated(value: boolean) {
    memoryAuthenticated = value;
    const store = storage();
    if (!store) return;
    if (value) store.setItem(SESSION_KEY, "1");
    else store.removeItem(SESSION_KEY);
  },
  get user() {
    return readUser();
  },
  set user(value: User) {
    memoryUser = value;
    storage()?.setItem(USER_KEY, JSON.stringify(value));
  },
  get lines(): Line[] {
    const raw = storage()?.getItem(LINES_KEY);
    if (!raw) return memoryLines.map((line) => ({ ...line }));
    try {
      const parsed = JSON.parse(raw) as Line[];
      return parsed.map((line) => ({ ...line }));
    } catch {
      return memoryLines.map((line) => ({ ...line }));
    }
  },
  set lines(value: Line[]) {
    memoryLines = value.map((line) => ({ ...line }));
    storage()?.setItem(LINES_KEY, JSON.stringify(memoryLines));
  },
  get stations(): Station[] {
    const raw = storage()?.getItem(STATIONS_KEY);
    if (!raw) return memoryStations.map((station) => ({ ...station }));
    try {
      const parsed = JSON.parse(raw) as Station[];
      return parsed.map((station) => ({ ...station }));
    } catch {
      return memoryStations.map((station) => ({ ...station }));
    }
  },
  set stations(value: Station[]) {
    memoryStations = value.map((station) => ({ ...station }));
    storage()?.setItem(STATIONS_KEY, JSON.stringify(memoryStations));
  },
  get configs(): Record<string, StationConfig> {
    const raw = storage()?.getItem(CONFIGS_KEY);
    if (!raw) return { ...memoryConfigs };
    try {
      return JSON.parse(raw) as Record<string, StationConfig>;
    } catch {
      return { ...memoryConfigs };
    }
  },
  set configs(value: Record<string, StationConfig>) {
    memoryConfigs = { ...value };
    storage()?.setItem(CONFIGS_KEY, JSON.stringify(memoryConfigs));
  },
  get history(): Record<string, MockRevision[]> {
    const raw = storage()?.getItem(HISTORY_KEY);
    if (!raw) return { ...memoryHistory };
    try {
      return JSON.parse(raw) as Record<string, MockRevision[]>;
    } catch {
      return { ...memoryHistory };
    }
  },
  set history(value: Record<string, MockRevision[]>) {
    memoryHistory = { ...value };
    storage()?.setItem(HISTORY_KEY, JSON.stringify(memoryHistory));
  },
  get items() {
    return memoryItems;
  },
  set items(value: MockItem[]) {
    memoryItems = value;
  },
  get priorStatus() {
    return { ...memoryPriorStatus };
  },
  set priorStatus(value: Record<string, string>) {
    memoryPriorStatus = { ...value };
  },
  get artifacts() {
    return memoryArtifacts;
  },
  set artifacts(value: Record<string, MockArtifact[]>) {
    memoryArtifacts = value;
  },
  get documents() {
    return memoryDocuments;
  },
  set documents(value: MockStoredDocument[]) {
    memoryDocuments = value;
  },
  get itemRevisions() {
    return memoryItemRevisions;
  },
  set itemRevisions(value: Record<string, MockItemRevision[]>) {
    memoryItemRevisions = value;
  },
  get messages() {
    return memoryMessages;
  },
  set messages(value: Record<string, MockMessage[]>) {
    memoryMessages = value;
  },
  get apiKeys(): ApiKey[] {
    return memoryApiKeys.map((key) => ({ ...key }));
  },
  set apiKeys(value: ApiKey[]) {
    memoryApiKeys = value.map((key) => ({ ...key }));
  },
  get mcpSessions(): MockMcpSession[] {
    return memoryMcpSessions.map((row) => ({ ...row }));
  },
  set mcpSessions(value: MockMcpSession[]) {
    memoryMcpSessions = value.map((row) => ({ ...row }));
  },
  get sendBacks(): MockSendBack[] {
    return memorySendBacks.map((row) => ({ ...row }));
  },
  set sendBacks(value: MockSendBack[]) {
    memorySendBacks = value.map((row) => ({ ...row }));
  },
  get decisions(): MockDecision[] {
    return memoryDecisions.map((row) => ({ ...row }));
  },
  set decisions(value: MockDecision[]) {
    memoryDecisions = value.map((row) => ({ ...row }));
  },
  get links(): MockLink[] {
    return memoryLinks.map((row) => ({ ...row }));
  },
  set links(value: MockLink[]) {
    memoryLinks = value.map((row) => ({ ...row }));
  },
  get projects(): Project[] {
    return memoryProjects.map((row) => ({ ...row }));
  },
  set projects(value: Project[]) {
    memoryProjects = value.map((row) => ({ ...row }));
  },
  get projectRules(): Record<string, ProjectRules> {
    return Object.fromEntries(
      Object.entries(memoryProjectRules).map(([id, row]) => [id, { ...row }]),
    );
  },
  set projectRules(value: Record<string, ProjectRules>) {
    memoryProjectRules = Object.fromEntries(
      Object.entries(value).map(([id, row]) => [id, { ...row }]),
    );
  },
  get projectRulesHistory(): Record<string, MockProjectRulesRevision[]> {
    return Object.fromEntries(
      Object.entries(memoryProjectRulesHistory).map(([id, rows]) => [
        id,
        rows.map((row) => ({ ...row })),
      ]),
    );
  },
  set projectRulesHistory(value: Record<string, MockProjectRulesRevision[]>) {
    memoryProjectRulesHistory = Object.fromEntries(
      Object.entries(value).map(([id, rows]) => [
        id,
        rows.map((row) => ({ ...row })),
      ]),
    );
  },
  get agents(): Agent[] {
    const raw = storage()?.getItem(AGENTS_KEY);
    if (!raw) return memoryAgents.map((agent) => ({ ...agent }));
    try {
      const parsed = JSON.parse(raw) as Agent[];
      return parsed.map((agent) => ({ ...agent }));
    } catch {
      return memoryAgents.map((agent) => ({ ...agent }));
    }
  },
  set agents(value: Agent[]) {
    memoryAgents = value.map((agent) => ({ ...agent }));
    storage()?.setItem(AGENTS_KEY, JSON.stringify(memoryAgents));
  },
};

export function resetMockDb() {
  memoryAuthenticated = false;
  memoryUser = createMockUser();
  memoryStations = [];
  memoryLines = [];
  memoryConfigs = {};
  memoryHistory = {};
  memoryItems = [];
  memoryPriorStatus = {};
  memoryArtifacts = {};
  memoryDocuments = [];
  memoryItemRevisions = {};
  memoryMessages = {};
  memoryApiKeys = [];
  memoryMcpSessions = [];
  memorySendBacks = [];
  memoryDecisions = [];
  memoryLinks = [];
  memoryProjects = [];
  memoryProjectRules = {};
  memoryProjectRulesHistory = {};
  memoryAgents = [];
  const store = storage();
  store?.removeItem(SESSION_KEY);
  store?.removeItem(USER_KEY);
  store?.removeItem(STATIONS_KEY);
  store?.removeItem(LINES_KEY);
  store?.removeItem(CONFIGS_KEY);
  store?.removeItem(HISTORY_KEY);
  store?.removeItem(AGENTS_KEY);
}

export function demoMcpSessions(now = new Date()): MockMcpSession[] {
  const minute = 60_000;
  const hour = 60 * minute;
  const day = 24 * hour;
  const ago = (ms: number) => new Date(now.getTime() - ms).toISOString();
  return [
    {
      id: "a1111111-1111-4111-8111-111111111111",
      clientName: "Example Assistant",
      clientVersion: "1.2.3",
      connectedAt: ago(hour),
      lastActivityAt: ago(2 * minute),
    },
    {
      id: "b2222222-2222-4222-8222-222222222222",
      clientName: "Sample Editor",
      clientVersion: "0.9.0",
      connectedAt: ago(4 * day),
      lastActivityAt: ago(3 * day),
    },
    {
      id: "c3333333-3333-4333-8333-333333333333",
      clientName: "",
      clientVersion: null,
      connectedAt: ago(6 * hour),
      lastActivityAt: ago(5 * hour),
    },
  ];
}
