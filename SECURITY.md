# Security policy

## Reporting a vulnerability

Please **don't** report security issues in public issues or pull requests.
Report them privately through GitHub instead:
[Report a vulnerability](https://github.com/karoloslykos/roborocksdk/security/advisories/new).

Please include what's affected (library, roborockctl, roborocktui or roborockmcp),
the version or commit, and steps to reproduce. You'll get a reply within a week,
and a fix or a plan once the report is confirmed.

## Supported versions

roborocksdk is pre-1.0. Security fixes go into the latest release only.

## Scope notes

- **Saved login:** the tools share a login, stored in `roborock/state.json` in your
  user configuration directory and readable only by you. It contains your account's
  credentials and the keys of your vacuums. Anyone who can read it can control them.
- **The vacuum's protocol:** how traffic on your network is encrypted is up to
  Roborock's firmware. Weaknesses in the protocol itself are for Roborock to fix.
- **roborockmcp** lets an AI assistant control the vacuum. `--read-only` prevents
  that, and what can't be undone needs `--allow-delete`. A way around either is a
  vulnerability.
