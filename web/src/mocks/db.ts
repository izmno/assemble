import type {
  ApiKey,
  Artifact,
  Item,
  SendBackEntry,
  Station,
  StationConfig,
  User,
} from "@/lib/api/types";

export type MockItem = Omit<Item, "createdBy" | "status"> & {
  status?: string;
};

export type MockRevision = {
  savedBy: string | null;
  savedAt: string;
  changed: string[];
  config: StationConfig;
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

export type MockSendBack = {
  itemId: string;
  title: string;
  status: SendBackEntry["status"];
  fromStationId: string;
  toStationId: string;
  at: string;
};

const SESSION_KEY = "assemble.mock.authenticated";
const USER_KEY = "assemble.mock.user";
const STATIONS_KEY = "assemble.mock.stations";
const CONFIGS_KEY = "assemble.mock.configs";
const HISTORY_KEY = "assemble.mock.history";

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
let memoryConfigs: Record<string, StationConfig> = {};
let memoryHistory: Record<string, MockRevision[]> = {};
let memoryItems: MockItem[] = [];
let memoryArtifacts: Record<string, MockArtifact[]> = {};
let memoryMessages: Record<string, MockMessage[]> = {};
let memoryApiKeys: ApiKey[] = [];
let memorySendBacks: MockSendBack[] = [];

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
  get artifacts() {
    return memoryArtifacts;
  },
  set artifacts(value: Record<string, MockArtifact[]>) {
    memoryArtifacts = value;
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
  get sendBacks(): MockSendBack[] {
    return memorySendBacks.map((row) => ({ ...row }));
  },
  set sendBacks(value: MockSendBack[]) {
    memorySendBacks = value.map((row) => ({ ...row }));
  },
};

export function resetMockDb() {
  memoryAuthenticated = false;
  memoryUser = createMockUser();
  memoryStations = [];
  memoryConfigs = {};
  memoryHistory = {};
  memoryItems = [];
  memoryArtifacts = {};
  memoryMessages = {};
  memoryApiKeys = [];
  memorySendBacks = [];
  const store = storage();
  store?.removeItem(SESSION_KEY);
  store?.removeItem(USER_KEY);
  store?.removeItem(STATIONS_KEY);
  store?.removeItem(CONFIGS_KEY);
  store?.removeItem(HISTORY_KEY);
}
