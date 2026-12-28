List board items, newest first, at most 200.

Omit stationId to list every item. Pass inbox to list items that have no station. Pass a station id to list that station. An unknown station id is an empty list.

Omit projectId to list items across all projects. Pass a project id from list_projects to list that project. Pass none to list items with no project. An unknown project id is an empty list. stationId and projectId combine when both are set.

Each item has id, title, stationId, status, statusChangedAt, claim, and project. stationId is null for an Inbox item. This result has no station name; list_work has station names. project is {"id","name"} or null when the item has none. claim is the active claim or null. A claim's agent is {"id","name"} or null.

Any signed-in caller can list items. Signing in with OAuth or an API key works the same way.
