Read one project with its rules and the rulesRevision needed to change them.

Pass projectId from list_projects. The result is id, name, description, rules, and rulesRevision. description is null when the project has none. rules is "" and rulesRevision is 0 when the rules were never saved.

Any signed-in caller can read a project.

Errors: invalid_request, not_found, unavailable.
