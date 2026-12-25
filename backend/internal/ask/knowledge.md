# Signing.co.za help knowledge

Version: 2026-12-25. Written from the live site and the source code on main.
Use this file as the only source of facts about Signing.co.za. If a fact is not here, the answer is that we do not have that information, followed by the contact email.

Contact email for anything not covered here: sterling@thoughtful.co.za

Status words used below:
- LIVE: available today.
- NOT RELEASED YET: planned or described on the site, but not available today. Say so plainly.

## About Signing.co.za
Status: LIVE. Page: https://signing.co.za/
- Signing.co.za is an electronic signing service for South African businesses, built by Thought (Pty) Ltd.
- A business prepares a document, sends one short signing link, the client reads and signs it in the browser, and the finished document becomes a sealed PDF with an audit trail.
- It is free to use today. There are no payments on Signing.co.za today.
- The source code is open source under the MIT licence: https://github.com/thoughtful-za/signing
- The service runs in AWS Cape Town (af-south-1).
- Emails from Signing.co.za come from noreply@signing.co.za.

## What is live and what is not
LIVE today:
- Creating an account with the invitation code, email and WhatsApp verification.
- Signing in with a password or an email magic link, with optional 2FA.
- Businesses, team members, roles, Titles and Specimens.
- Document templates with an A4 editor, and signing packages with short links.
- Client signing in the browser, with no account needed for the client.
- Company-side Auto-Sign and countersigning.
- Sealed PDF download and the audit trail. Sealing currently runs in local sealing mode (see Sealing).
- REST API at https://s.thought.bz and API keys. Webhook addresses can be saved, but webhooks are not delivered yet.
- The embeddable signing widget embed.js.
- The public help guide for 2FA at https://signing.co.za/help/enable-2fa

NOT RELEASED YET:
- Paying: invoices, EFT and PayShap payment collection, and payment reports. Page: https://signing.co.za/features
- GlobalSign AATL sealing through the USB token bridge in the office. Until it goes live, final PDF sealing runs in local sealing mode.
- Part 2 "Seal & Verify" public tools: browser Drop & Seal, the public PDF check page, the desktop folder watcher app, and the multi-language SDKs. These are described on the Features page and in the whitepaper, but they are not available on the site today.
- Webhook delivery. Webhook addresses can be saved, but Signing.co.za does not send webhook calls yet. To check if a document is signed, look at the package in the app or use the API to read its status.
- AI features inside the app, such as AI drafting or AI risk checks.

## Creating an account
Status: LIVE. Page: https://signing.co.za/signup
1. Open https://signing.co.za/signup
2. Enter the invitation code. Sign-up is invitation-only. If you do not have the code, email sterling@thoughtful.co.za
3. Enter your full name, email address, and mobile number. The country code starts at +27 for South Africa.
4. A password is optional. You can sign in with an email magic link instead.
5. Verify your email with the code sent by email, and verify your mobile number with the code sent by WhatsApp.
6. Both must be verified before you can use the dashboard.
- Your full name must look like a real person's name: at least two words, letters only, no digits.
- If you were invited to a business by email, the invitation link lets you join without the invitation code.

## Signing in
Status: LIVE. Page: https://signing.co.za/login
- Sign in with your email and password, or ask for a magic sign-in link by email. The magic link works for 5 minutes and can be used once. It comes from noreply@signing.co.za
- If 2FA is on, you then type the 6-digit code from your authenticator app.
- You can see your signed-in devices and log out, or log out all devices.

## 2FA (two-factor authentication)
Status: LIVE. Pages: https://signing.co.za/help/enable-2fa and https://signing.co.za/app/security
- 2FA means signing in takes two proofs: your password, plus a 6-digit code from an authenticator app on your phone. The code changes about every 30 seconds.
- You must turn on 2FA before you create a business. Admin, Manager and Filer roles need 2FA, and so does anyone with a Specimen. A Clerk can work without 2FA unless the business turns on "Require 2FA for all members" or the Clerk has a Specimen.
- People who only sign a document from a signing link do not need an account or 2FA.
- Setup steps:
  1. Install a free authenticator app on your phone, such as Google Authenticator or Microsoft Authenticator.
  2. Sign in and open Security: https://signing.co.za/app/security. Choose Start 2FA setup.
  3. Scan the QR code with the app. If you are on the same phone, copy the setup key and paste it into the app instead.
  4. Type the 6 numbers from the app into Signing.co.za and choose Verify and enable 2FA.
  5. Save your recovery codes. They are shown only once. Keep them somewhere safe, not only on the same phone.
- The authenticator app is free and works without internet or signal.
- If a code is rejected: turn on automatic date and time on the phone, use the newest code, check you are reading the Signing.co.za entry, and type digits only.
- Lost phone: email sterling@thoughtful.co.za from the email address on your account. Never send a password or a code by email.
- Never share a 6-digit code or recovery codes with anyone. Signing.co.za staff never ask for them.

## One-time codes (OTP)
Status: LIVE. Page: https://signing.co.za/signup
- At sign-up, Signing.co.za sends a one-time code by email and another by WhatsApp, to check that the email address and phone number belong to you.
- These sign-up codes are different from 2FA codes, which come from an authenticator app.

## Businesses, team and roles
Status: LIVE. Page: https://signing.co.za/app
- After 2FA is on, choose Create Business. You become its first Admin and need a Title, for example Administrator.
- One account can belong to several businesses.
- An Admin invites people by email. The invited person verifies their WhatsApp number and sets a Title.
- Roles: Admin (settings, team, API keys, all documents), Manager (templates and documents from them), Filer (views, downloads and deletes documents), Clerk (creates documents and signing links from allowed templates).
- Each member has one Title per business, for example Director or HR Manager. Titles decide who can sign on the company side and who can see which templates.
- Specimen: a saved signature and initials for signing on the company side. An Admin enables it. It needs 2FA. It can be drawn or uploaded as an image, not typed.

## Templates and documents
Status: LIVE. Page: https://signing.co.za/app
- Model: Business, then Document Templates, then Package.
- A template is written in an A4 editor and can have fields: text, full name, address, date, ID or passport number, phone, email, number, dropdown, radio, checkbox, initials and signature.
- ID number, passport, phone and email fields check the format only. They do not verify identity with an outside service.
- Initials and signatures are separate fields. Initials can be asked for on every page.
- A package bundles one or more templates into one signing link.

## Sending a document to sign
Status: LIVE. Page: https://signing.co.za/app
1. Sign in and open your business.
2. Create a package from a template.
3. Fill in any details you already know.
4. Send the package. Signing.co.za creates a short link like https://signing.co.za/s/ followed by 12 characters.
5. Copy the link and share it yourself, for example by WhatsApp or email. Signing.co.za does not send the signing link to the client for you.
- A signing link lasts 30 days by default, and up to 90 days. A shorter expiry can be set.
- A sender can add a PIN to a signing link. The client then needs the PIN to open it.

## Signing a document you received
Status: LIVE. Page: the signing link you were sent, https://signing.co.za/s/...
1. Open the link in any browser on a phone or computer. You do not need an account.
2. If asked, enter the PIN the sender gave you.
3. Read the document.
4. Choose "I agree to sign electronically".
5. Choose how you will sign: draw on screen, upload a picture, or use a typed cursive style.
6. Fill in any fields asked of you, and apply your initials and signature where asked. You can use "Sign all remaining" and "Apply initials to all remaining".
7. Choose Submit. You see a confirmation that it is signed.
- If the link has expired, ask the sender for a new one.
- If you did not expect the document, do not sign it. Contact the sender.

## After the client signs
Status: LIVE. Page: https://signing.co.za/app
- If the company side must sign too, the document may wait for a person with a Specimen to check and countersign, or it may be signed automatically with Company Auto-Sign.
- A reviewer can decline with a reason.
- When everyone has signed, the PDF is sealed and gets a last page with the signing audit summary.
- Statuses include draft, sent, half-signed, pending review, signed and declined.

## Sealing and sealed PDFs
Status: LIVE in local sealing mode. Page: https://signing.co.za/features
- A sealed PDF is locked so that any later change can be detected.
- Today, final sealing runs in local sealing mode. Sealing with the GlobalSign AATL certificate through the office USB token is not live yet.
- A PDF seal protects the file from unnoticed changes. It does not prove that what the document says is true.

## Audit trail and deleting documents
Status: LIVE. Page: https://signing.co.za/app
- Every view, signature and download is recorded in an audit trail that cannot be edited.
- Deleted documents go to Trash and are kept for a retention period set by the Admin, 12 months by default. An Admin can restore them during that time.

## Developers
Status: LIVE, except webhook delivery. Page: https://signing.co.za/docs
- REST API: https://s.thought.bz with an API key sent as Authorization: Bearer sk_... An Admin creates API keys.
- embed.js opens a signing link inside another website: https://signing.co.za/embed.js
- Webhook addresses can be saved, but delivery is not active yet.

## Paying
Status: NOT RELEASED YET. Page: https://signing.co.za/features
- Invoices, EFT and PayShap payment collection and payment reports are planned. They are not available today.

## Legal questions
- Signing.co.za is designed for South African electronic agreements under the ECT Act (Act 25 of 2002). Page: https://signing.co.za/whitepaper
- Signing.co.za cannot give legal advice. For questions about whether a document or signature is legally valid in a specific case, speak to an attorney.

## Contact
- Email: sterling@thoughtful.co.za
