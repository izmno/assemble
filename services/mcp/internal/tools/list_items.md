List board items, newest first, at most 200.

Omit stationId to list every item. Pass inbox to list items that have no station. Pass a station id to list that station. An unknown station id is an empty list.

Each item has id, title, stationId, status, and statusChangedAt. stationId is null for an Inbox item. This result has no station name; list_work has station names.

Any signed-in caller can list items. Signing in with OAuth or an API key works the same way.
