-- Built-in PDF type. If a user type already uses the name pdf
-- (ignoring case), the existing type keeps that name and the built-in
-- type is named pdf (built-in).
INSERT INTO artifacts_types (
    id, name, kind, version, media_type, max_bytes, created_by, created_at
)
SELECT
    '00000000-0000-4000-8000-000000000003',
    IF(
        EXISTS(
            SELECT 1
            FROM artifacts_types
            WHERE version = 1 AND name = 'pdf'
        ),
        'pdf (built-in)',
        'pdf'
    ),
    'pdf',
    1,
    'application/pdf',
    NULL,
    NULL,
    '2026-12-25 00:00:00.000000';
