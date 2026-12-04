# Browser automation for applications

Job applications are interactive, authenticated, and employer-specific. Public
APIs cover reading jobs, but they do not cover submitting an application without
the employer's own API key. The app therefore drives a real Chrome window with
Playwright.

Consequences:

- The browser runs on the machine running get hired. Workday login and challenge
  screens need that window; a remote Tailscale browser adds a streaming layer we
  do not need yet.
- Greenhouse and Ashby use their public forms. Workday uses a generic wizard
  walker because its fields and pages vary by tenant.
- The automation fills known fields and surfaces the rest in the app. It always
  stops for an explicit submission step.
- A persistent browser profile keeps session cookies. Passwords are not stored.
  The user signs in again when a session expires. This keeps the credential
  surface to the profile directory, which is owner-only.
- If a control cannot be automated, the browser is left open and the user can
  finish the step. Confirm submitted records the result without pretending the
  automation completed it.

The alternative, storing employer API keys or passwords in SQLite, would make
unattended submission possible but would add a secret with a larger blast radius
and no clean recovery when a tenant changes its login flow.
