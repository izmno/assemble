Add an item to the Inbox, or start it at a station of any line.

The creator is the signed-in user. The input has no user field, and an extra user field is rejected. Signing in with OAuth or an API key works the same way.

Title is required. It is trimmed, and it must be at most 200 characters. Description and source are optional. Omit stationId to leave the item in the Inbox. Pass a station id to start the item at that station. The station may be a station of any line.

A new item should belong to a project. Without one, agents that pick it up get no project rules, and the item is missing when the board shows one project. Before you create an item, call list_projects and pass the id of the project that the work is for as projectId. If none fits, or more than one could, ask the user. Omit projectId only when the user wants no project, or when there are no projects. Use `set_item_project` to correct it later.

A new item has status in_progress. The result is the stored item: id, title, stationId, status, createdAt, and project. stationId is null for an Inbox item. This result has no station name; list_work has station names. project is {"id","name"} or null when the item has none.

This call is not idempotent. The same input again creates a second item.

Errors are invalid_request when the title is missing or too long, when the station is not a station of any line, when projectId is empty, malformed, or unknown, or when the board rejects the body, and unavailable when the board is down.
