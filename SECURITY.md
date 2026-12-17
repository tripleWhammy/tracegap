# Security policy

## Reporting a vulnerability

Please report a vulnerability privately, not in a public issue or pull request.

Use the repository's **Security** tab, then **Report a vulnerability**, to open a private
security advisory. Describe the problem, the version or commit you tested, and the input or steps
that show it. The maintainers answer reports there, and the fix and advisory are coordinated with
you before anything is made public.

## Scope

tracegap reads OTLP trace files and writes a report. It opens no network connection and never
writes to its inputs. Of particular interest are inputs that make it crash, hang, use unbounded
memory, write outside the requested output, or put unescaped input text into a report.

## Supported versions

Only the latest release receives security fixes.
