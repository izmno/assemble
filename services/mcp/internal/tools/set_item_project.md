Move an item to another project, or take it out of its project.

Pass itemId of the item and projectId of the destination. Call list_projects first to find the project id. projectId is required. Send null to store no project. Leaving projectId out never clears a project.

An item at a station stays there and finishes on its line. An item in the Inbox starts on the line of its new project. Agents get the rules of the new project from then on. An agent already working on the item has read the old ones. Check claim in get_item first.

The result is the item id and title, the new project, and previousProject. project and previousProject are {"id","name"} or null. previousProject is the project the item had when this call read it before the write. The answer gives the previous project because Assemble keeps no history of an item's project.

Repeating the same project stores the same project. The title, description, source, station, and status stay as they are.

Any signed-in caller can move an item. Signing in with OAuth or an API key works the same way.

Errors are invalid_request when projectId is missing, empty, malformed, or unknown, or when the arguments are not valid; not_found when itemId is unknown or malformed; stale_revision when the item was changed twice while this call ran; and unavailable when the board is down.
