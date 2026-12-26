import { screen, within } from "@testing-library/react";
import type { UserEvent } from "@testing-library/user-event";

export function itemBoardLink() {
  const crumb = screen.queryByRole("navigation", { name: "Breadcrumb" });
  if (crumb) {
    return within(crumb).getByRole("link", { name: "Board" });
  }
  const heading = screen.getByRole("heading", { level: 1 });
  const header = heading.closest("header");
  if (header instanceof HTMLElement) {
    return within(header).getByRole("link", { name: "Board" });
  }
  return screen.getByRole("link", { name: "Back to Board" });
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
