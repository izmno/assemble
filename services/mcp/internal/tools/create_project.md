Add a project with a name and an optional description.

Call list_projects first. Add a project only when the user asks for one.

Name is required. It is trimmed, and it must be 1 to 64 characters. Names are unique ignoring case. At most 100 projects can be stored.

Description is optional. Omit it, send null, or send an empty string when the project has none. A description is at most 500 characters and is stored as sent.

The result is the stored project: id, name, and description. description is null when the project has none.

This call is not idempotent. The same name again is name_taken.

Any signed-in caller can add a project. Signing in with OAuth or an API key works the same way.

Errors are invalid_request when the name or description is missing or outside its limit, when 100 projects are already stored, or when the arguments are not valid; name_taken when another project already has that name; and unavailable when the board is down.
