Submit the next version of the result for an item at its current station.

The item then goes to inspection or review. Only type text exists. Omit type, or set it to text.

Pass agent to submit as a named agent. Omit agent, or send null, to submit with no agent. An unknown or empty agent name is invalid_request. The stored version includes agent as {"id","name"} or null.

An Inbox item in progress can be submitted. Submitting the first artifact places an Inbox item at the first station of its project's line, or the first line when the item has no project or its project has no line of its own. no_stations is returned when that line has no stations, and nothing is stored. An item whose status is not in progress or changes requested, or an Inbox item that is not in progress, is not_accepting_artifact. Another user's active builder claim is already_claimed.
