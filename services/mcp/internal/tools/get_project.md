Read one project with its rules and the rulesRevision needed to change them.

Pass projectId from list_projects. The result is id, name, description, rules, rulesRevision, and lineId. description is null when the project has none. rules is "" and rulesRevision is 0 when the rules were never saved. lineId is null for the first line and list_lines gives the names.

Any signed-in caller can read a project.

Errors: invalid_request, not_found, unavailable.
