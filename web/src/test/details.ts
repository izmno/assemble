import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { openItemEdit } from "./item-page-helpers";

// Opens the Details tab when the wide layout shows Conversation and Details.
export async function openDetailsTab() {
  const tab = screen.queryByRole("tab", { name: "Details" });
  if (!tab || tab.getAttribute("aria-selected") === "true") return;
  const user = userEvent.setup();
  await user.click(tab);
}

export async function startItemEdit() {
  const user = userEvent.setup();
  await openItemEdit(user);
}
