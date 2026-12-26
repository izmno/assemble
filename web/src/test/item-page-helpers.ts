import { screen, within } from "@testing-library/react";
import type { UserEvent } from "@testing-library/user-event";

export function itemPage() {
  const page = document.querySelector("[data-slot='item-page']");
  if (!(page instanceof HTMLElement)) throw new Error("missing item page");
  return page;
}

export function itemHeader() {
  const header = document.querySelector("main header");
  if (!(header instanceof HTMLElement)) throw new Error("missing header");
  return header;
}

export function itemBoardLink() {
  const crumb = screen.queryByRole("navigation", { name: "Breadcrumb" });
  if (crumb) {
    return within(crumb).getByRole("link", { name: "Board" });
  }
  const page = document.querySelector("[data-slot='item-page']");
  if (page instanceof HTMLElement) {
    return within(page).getByRole("link", { name: "Board" });
  }
  return screen.getByRole("link", { name: "Back to Board" });
}

export async function findVersionMenu() {
  return screen.findByRole("combobox", { name: "Version" });
}

export function versionMenu() {
  return screen.getByRole("combobox", { name: "Version" });
}

export function selectedVersionText() {
  const select = versionMenu();
  if (!(select instanceof HTMLSelectElement)) {
    throw new Error("version menu is not a select");
  }
  return select.selectedOptions[0]?.textContent ?? "";
}

export async function openDocumentMenu(user: UserEvent) {
  await user.click(
    await screen.findByRole("button", { name: "Document actions" }),
  );
  await screen.findByRole("menu");
}

export async function openItemMenu(user: UserEvent, title?: string) {
  const name = title ? `Actions for ${title}` : /Actions for /;
  await user.click(await screen.findByRole("button", { name }));
  await screen.findByRole("menu");
}

export async function chooseItemAction(
  user: UserEvent,
  action: string,
  title?: string,
) {
  await openItemMenu(user, title);
  await user.click(await screen.findByRole("menuitem", { name: action }));
}

export async function openItemEdit(user: UserEvent, title?: string) {
  await chooseItemAction(user, "Edit", title);
}

export async function chooseConversationStation(
  user: UserEvent,
  label: string,
) {
  const aside = await screen.findByRole("complementary", {
    name: "Conversation",
  });
  const toggle = await within(aside).findByRole("button", {
    name: /Earlier stations/,
  });
  if (toggle.getAttribute("aria-expanded") !== "true") {
    await user.click(toggle);
  }
  await user.click(within(aside).getByRole("button", { name: label }));
}
