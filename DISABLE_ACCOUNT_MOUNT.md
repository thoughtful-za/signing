# Disable my account: where to mount the UI

These components are built but not mounted, because App.tsx and SecurityPage.tsx are being rebuilt separately.

## Security page
In the Security page, after the last card:

    import { DisableAccountPanel } from "../components/DisableAccountPanel";
    ...
    <DisableAccountPanel onDisabled={() => navigate("/login?disabled=1")} />

If onDisabled is left out, the panel sends the browser to /login?disabled=1 itself.

## Re-enable screen
In App.tsx routes:

    import { ReenableAccountPage } from "./components/ReenableAccountPage";
    ...
    <Route path="/auth/re-enable/:token" element={<ReenableAccountPage />} />

The emailed link is https://signing.co.za/auth/re-enable/<token>. /auth/* already reaches the SPA shell.

## Sign-in page
From web/src/components/ReenableAccountPage.tsx:

- AccountDisabledBanner: show when the URL has ?disabled=1.
- DisabledAccountNotice: show when login returns 403 with code "account_disabled". The shared api() helper drops the status and code, so call accountRequest from ./accountApi for the login request, or extend api() to expose them.
- ReenableRequestLink: put under the sign-in buttons. It asks for a re-enable email and always shows the same message.

## Magic link page
When POST /v1/auth/magic/consume returns 403 with code "account_disabled", go to /auth/re-enable/<reenableToken> from the response.
