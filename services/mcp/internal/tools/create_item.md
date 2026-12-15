Add an item to the Inbox, or start it at a station on the line.

The creator is the signed-in user. The input has no user field, and an extra user field is rejected. Signing in with OAuth or an API key works the same way.

Title is required. It is trimmed, and it must be at most 200 characters. Description and source are optional. Omit stationId to leave the item in the Inbox. Pass a station id to start the item at that station. The station must be on the line.

A new item has status in_progress. The result is the stored item: id, title, stationId, status, and createdAt. stationId is null for an Inbox item. This result has no station name; list_work has station names.

This call is not idempotent. The same input again creates a second item.

Errors are invalid_request when the title is missing or too long, when the station is not on the line, or when the board rejects the body, and unavailable when the board is down.
