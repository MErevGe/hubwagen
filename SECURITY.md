# Security Policy

Please report vulnerabilities privately via GitHub's security advisories:
*Security* tab → *Report a vulnerability*. Do not open public issues for
security problems.

Only the latest release is supported with fixes.

## Notes for users

- The Windows `softgl` bundle contains Mesa DLLs. Their download is pinned by
  sha256 in the release workflow.
- Nexus credentials are only persisted if "Remember password" is enabled, and
  the preferences file is not encrypted.
- Plain-http Nexus URLs require an explicit opt-in because HTTP Basic auth
  sends credentials in cleartext.
