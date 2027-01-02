Add a project with a name and an optional description and rules.

Call list_projects first. Add a project only when the user asks for one.

Name is required, trimmed, 1 to 64 characters, unique ignoring case. At most 100 projects can be stored.

Description is optional. Omit it, send null, or send "" when the project has none. At most 500 characters, stored as sent.

rules is optional, at most 10,000 characters. New rules replace the whole text, so read the current rules with get_project first and keep what should stay. Rules are changed only when the user asks. Omit rules or send "" to store no rules.

lineId comes from list_lines. Omit it or send null to use the first line. null means the first line.

The result is id, name, description, rules, rulesRevision, and lineId. description is null when the project has none. rules is "" and rulesRevision is 0 when no rules were stored. lineId is null when the project uses the first line.

This call is not idempotent. The same name again is name_taken.

Any signed-in caller can add a project.

Errors: invalid_request, name_taken, unavailable.
