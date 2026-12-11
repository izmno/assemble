import type { Item, Station, User } from "@/lib/api/types";

export type MockItem = Omit<Item, "createdBy">;

const SESSION_KEY = "assemble.mock.authenticated";
const USER_KEY = "assemble.mock.user";
const STATIONS_KEY = "assemble.mock.stations";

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
let memoryItems: MockItem[] = [];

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
  get items() {
    return memoryItems;
  },
  set items(value: MockItem[]) {
    memoryItems = value;
  },
};

export function resetMockDb() {
  memoryAuthenticated = false;
  memoryUser = createMockUser();
  memoryStations = [];
  memoryItems = [];
  const store = storage();
  store?.removeItem(SESSION_KEY);
  store?.removeItem(USER_KEY);
  store?.removeItem(STATIONS_KEY);
}
