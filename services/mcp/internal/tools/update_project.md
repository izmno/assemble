Change a project's name, description, or both.

Pass projectId from list_projects. At least one of name or description is required. Omitted fields stay as they are.

Name is trimmed and 1 to 64 characters. Changing only the letter case of this project's own name stores the new spelling. A name another project has, ignoring case, is name_taken.

Description replaces the current description. An empty string or null removes it. Omit description to keep the current value. A description is at most 500 characters and is stored as sent.

The result is the stored project after the change: id, name, and description. description is null when the project has none.

Repeating the same values stores the same project.

Any signed-in caller can change a project. Signing in with OAuth or an API key works the same way.

Errors are invalid_request when neither name nor description is sent, when a field is outside its limit, or when the arguments are not valid; not_found when projectId is unknown or malformed; name_taken when another project already has that name; and unavailable when the board is down.
