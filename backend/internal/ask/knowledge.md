# Signing.co.za help knowledge

Version: 2026-12-25 (afternoon). Written from the live site and the source code on main.
Use this file as the only source of facts about Signing.co.za. If a fact is not here, the answer is that we do not have that information, followed by the contact email.

Contact email for anything not covered here: sterling@thoughtful.co.za

Status words used below:
- LIVE: available today.
- NOT BUILT YET: planned or described on the site, but not available today. Say so plainly.

## About Signing.co.za
Status: LIVE. Page: https://signing.co.za/
- Signing.co.za is an electronic signing service for South African businesses, built by Thought (Pty) Ltd.
- A business prepares a document, sends one short signing link, the client reads and signs it in the browser, and the finished PDF gets a signing record on its last page.
- It is free to use today. There are no payments on Signing.co.za today.
- Free usage limits: 100 active templates per business (archived templates do not count), 100 members per business including pending invitations, 10 businesses per person, 10 active API keys per business, 200 API calls a minute per business for API key traffic, 5 verification codes or sign-in links an hour, 100 AI requests a day per business shared by the template Helper and Clients AI, and 10 agreements per package. There is no limit on clients or on packages sent. Signed files are kept. A business that is already over a limit keeps what it has; only new additions are blocked. When a business limit is reached, Signing.co.za asks the person to slow down and lets them say what limit and monthly cost would suit them. A power-up package is being considered, but it is not available yet. The weekly Clients tidy does not use the daily AI request allowance.
- The source code is open source under the MIT licence: https://github.com/thoughtful-za/signing
- The service runs in AWS Cape Town (af-south-1).
- Emails from Signing.co.za come from noreply@signing.co.za.

## What is live and what is not
LIVE today:
- Creating an account with the invitation code, email and WhatsApp verification.
- Signing in with a password (if you set one) or an email magic link, with optional 2FA. Logins last until you log out.
- Your Profile page, and disabling your own account.
- Businesses, team members, roles, job titles, Title Matcher and Specimens.
- Document templates with an A4 editor, template preview links, and signing packages with short links.
- Client signing in the browser, with no account needed for the client.
- Business Auto-Sign and signing for the business after review.
- Finished PDF download and the audit trail.
- REST API at https://s.thought.bz and API keys, including renaming a key. Webhook addresses can be saved, but webhooks are not delivered yet.
- The embeddable signing widget embed.js.
- Help guides: https://signing.co.za/help/enable-2fa and https://signing.co.za/help/roles
- Security: off until an Admin or Manager turns it on. It checks a package when it is sent and alerts Admins and Managers if something looks out of line.

NOT BUILT YET:
- Get paid: invoices, EFT and PayShap payment collection, and payment reports. On the site this section is called Get paid, and it is marked To be released. Page: https://signing.co.za/features
- A certificate seal on the finished PDF (the GlobalSign AATL certificate). Today no certificate is applied.
- The public PDF checker page where anyone could check a PDF. Today /verify is the page where you confirm your email and WhatsApp number at sign-up.
- Browser Drop & Seal.
- The Windows and Mac desktop folder watcher app.
- Multi-language SDKs.
- AI writing of contracts or templates. The answers box only explains how to use Signing.co.za. Security risk checks are live and separate from the answers box.
- Webhook delivery. Webhook addresses can be saved, but Signing.co.za does not send webhook calls yet. To check if a document is signed, look at the package in the app or use the API to read its status.
- Reminders for packages that have stalled.

## Creating an account
Status: LIVE. Page: https://signing.co.za/signup
1. Open https://signing.co.za/signup
2. Enter the invitation code. Sign-up is invitation-only. If you do not have the code, email sterling@thoughtful.co.za
3. Enter your full name, email address, and mobile number. The country code starts at +27 for South Africa.
4. A password is optional. You can leave it empty and sign in with an email magic link instead. You can set a password later on the Security page.
5. Verify your email with the code sent by email, and verify your mobile number with the code sent by WhatsApp. Each code is checked right next to its field.
6. Both must be verified before you can use the dashboard.
- Your full name must look like a real person's name: at least two words, letters only, no digits.
- If you were invited to a business by email, the invitation link lets you join without the invitation code.

## One-time codes (OTP)
Status: LIVE. Page: https://signing.co.za/signup
- At sign-up, Signing.co.za sends a one-time code by email and another by WhatsApp, to check that the email address and phone number belong to you.
- A code stays the same for 4 hours. If you ask for the code again within that time, you get the same code again, so an older message with that code still works. After 5 wrong tries the code stops working.
- You can ask for at most 5 verification codes or sign-in links an hour, for one email address, one WhatsApp number, or one account. If you ask too often, Signing.co.za tells you when you can try again. Asking for a magic link does not say whether that email has an account.
- These sign-up codes are different from 2FA codes, which come from an authenticator app.

## Signing in
Status: LIVE. Page: https://signing.co.za/login
- Sign in with your email and password, if you set a password, or ask for a magic sign-in link by email. The magic link works for 5 minutes and can be used once. It comes from noreply@signing.co.za
- If you forgot your password, or never set one, use the email magic link. Then you can set a new password on the Security page within 15 minutes.
- If 2FA is on, you then type the 6-digit code from your authenticator app, or one of your recovery codes.
- Logins last: you stay signed in on that browser until you log out or clear the browser's data. A sign-in that is still waiting for the 2FA code ends when you close the browser.
- On the Sessions page (https://signing.co.za/app/sessions) you can see your signed-in devices and log out, or log out all devices.

## Passwords
Status: LIVE. Page: https://signing.co.za/app/security
- A password is optional. The Security page has a password section where you can set or change it.
- A password needs at least 10 characters.
- To change it, first confirm it is you: with your current password, a 6-digit authenticator code or a recovery code, or by having signed in with the email link in the last 15 minutes.

## 2FA (two-factor authentication)
Status: LIVE. Pages: https://signing.co.za/help/enable-2fa and https://signing.co.za/app/security
- 2FA means signing in takes two proofs: your password or email link, plus a 6-digit code from an authenticator app on your phone. The code changes about every 30 seconds.
- You must turn on 2FA before you create a business. Admin, Manager and Filer roles need 2FA, and so does anyone with an enabled Specimen. A Clerk can work without 2FA unless the business turns on "Require 2FA for all members" or the Clerk has an enabled Specimen.
- People who only sign a document from a signing link do not need an account or 2FA.
- Setup steps:
  1. Install a free authenticator app on your phone, such as Google Authenticator or Microsoft Authenticator.
  2. Sign in and open Security: https://signing.co.za/app/security. Choose Start 2FA setup.
  3. Scan the QR code with the app. If you are on the same phone, copy the setup key and paste it into the app instead.
  4. Type the 6 numbers from the app into Signing.co.za and choose Verify and enable 2FA.
  5. Save your recovery codes. They are shown only once. Keep them somewhere safe, not only on the same phone.
- Recovery codes: turning on 2FA gives you 8 recovery codes of 8 characters. Each one works once, in place of the 6-digit code, for example if you lose your phone. You can copy them or download them as a text file.
- You can turn 2FA off on the Security page with a 6-digit code or an unused recovery code. Your recovery codes then stop working, and you get new ones when you turn 2FA on again.
- The authenticator app is free and works without internet or signal.
- If a code is rejected: turn on automatic date and time on the phone, use the newest code, check you are reading the Signing.co.za entry, and type digits only.
- Lost phone and no recovery codes: email sterling@thoughtful.co.za from the email address on your account. Never send a password or a code by email.
- Never share a 6-digit code or recovery codes with anyone. Signing.co.za staff never ask for them.

## Profile
Status: LIVE. Page: https://signing.co.za/app/profile (choose Profile in the app menu)
- Your profile shows your full name, email address and phone number, and your role and job title in each business you belong to.
- You can change your name here. The name is shown in the top corner, on Team lists, and on business signatures made from then on.
- Your email address and phone number cannot be changed on this page.

## Disabling your account
Status: LIVE. Page: https://signing.co.za/app/security, section "Disable my account"
- Disabling pauses your account. Nothing is deleted.
1. Open Security and choose Disable my account.
2. Tick the box that confirms it.
3. Confirm it is you with your current password, your 6-digit authenticator code or a recovery code, or by having signed in with the email link in the last 15 minutes.
- After disabling: you are signed out on every phone and computer, your API keys stop working (and stay stopped after you come back), and you cannot sign in until you turn the account back on. Your documents, audit trails and signing links you already sent stay, and those links keep working for your clients.
- To come back: try to sign in, or open the sign-in page and choose "Turn my account back on". Signing.co.za emails you a link that works for 1 hour.
- If you are the only active Admin of a business that has other people in it, make someone else an Admin there first.

## Businesses, team and roles
Status: LIVE. Pages: https://signing.co.za/app and https://signing.co.za/help/roles
- After 2FA is on, choose Create Business. You become its first Admin and need a job title, for example Administrator.
- One account can belong to several businesses, at most 10. Each business keeps its own role, job title and Specimen for you.
- A business can have at most 100 members, counting people who have not yet accepted an invitation.
- An Admin invites people by email and chooses their role. The invited person verifies their WhatsApp number and sets a job title.
- Roles:
  - Admin: everything in the business. Invites, pauses and removes members, changes roles and job titles, turns Specimens on or off, manages templates, sees every package, moves packages to Trash and restores them, changes business settings, uses Title Matcher, and manages API keys and webhooks. Needs 2FA. A business must always keep at least one active Admin.
  - Manager: sees every template, including archived ones, and can create, edit and archive templates. Creates packages from any template and sends or declines any package. Sees packages they made, packages from templates they created, packages they signed for the business, and packages their job title may see. Needs 2FA. Cannot manage the team, job titles, settings, API keys or Trash.
  - Filer: sees every template that is not archived and creates packages from any of them. Sends or declines only packages they made. Sees every package, including Trash, and moves packages to Trash, but cannot restore them. Needs 2FA. Cannot edit templates or manage the team.
  - Clerk: sees the templates that list their job title and creates packages from them. Sends or declines only packages they made. Needs 2FA only if the business requires it for everyone or their Specimen is enabled. Cannot edit templates, see Trash or manage the team.
- Every member sees all the tabs in a business. If your role cannot use a tab, Signing.co.za will not save the change and will tell you why.
- Role, job title and Specimen are different things. The role decides what a person can manage. The job title decides which templates they can see and which documents they sign for the business. The Specimen is their saved signature and initials.

## Edit role
Status: LIVE. Page: the Team tab of your business. Guide: https://signing.co.za/help/roles
- Only an Admin can change someone's role after they joined.
1. Open the business and choose the Team tab.
2. In the Current team table, find the person and choose Edit role next to their role.
3. Choose the new Role. A line under the list explains what it can do.
4. Choose Save role. The new role applies straight away.
- If you change your own role from Admin to a lower role, Signing.co.za warns you and asks you to confirm with "Yes, change my role".
- The last active Admin cannot be moved to another role, paused or removed.
- An Admin cannot pause themselves, in the web app or through the API. Another Admin can pause them.
- Admin, Manager and Filer need 2FA. If the person has not turned on 2FA, the change to one of those roles is refused until they do.

## Job titles and Edit job title
Status: LIVE. Page: the Team tab of your business
- Each member has one job title per business, for example Director or HR Manager. Job titles decide who can sign on the business side and who can see which templates.
- Only an Admin can change a job title: on the Team tab, choose Edit job title next to the person, type the new job title and choose Save job title. Changing it can add or remove access to templates and business signing.

## Title Matcher
Status: LIVE. Page: the Title Matcher tab of your business (Admin only)
- Title Matcher compares the job titles of your team with the job titles listed on each template. If a template needs a job title that nobody on your team holds, or the person who holds it has their Specimen off, it tells you there, so no document gets stuck waiting for a business signature.
- Clients can still sign while there is a warning. Only the business signature waits until it is fixed.

## Initials
- Initials are the first letters of a person's names, used as a short sign-off, often on every page. A client adds their initials on the signing link where the document asks for them. A business member's saved initials are part of their Specimen.

## Specimen (saved signature and initials)
Status: LIVE. Page: the Specimen tab of your business
- A Specimen is the signature and initials a person saves for one business. Signature and initials are saved separately: you can draw each one or upload a PNG or JPG image. They cannot be typed.
- Anyone can save their own Specimen. An Admin turns it on (enables it). It needs 2FA. Once it is enabled, it can be placed on documents that the person's job title signs for the business.
- You can save your signature and initials before your Specimen is enabled. They are not used on any document until an Admin enables it.
- Every save adds a new version. Older versions are kept, and you can use an earlier version again.
- Copy between businesses: if you belong to more than one business, the Specimen tab lets you copy your saved signature or initials from another of your businesses, so you do not have to draw it again. Copying never enables the Specimen.
- Team Specimen column: the Current team table on the Team tab has a Specimen column. An Admin can choose Enable Specimen or Disable Specimen on a person's row.

## Templates and documents
Status: LIVE. Page: https://signing.co.za/app
- Model: Business, then Document Templates, then Package.
- A template is written in an A4 editor and can have fields: text, full name, address, date, ID or passport number, phone, email, number, dropdown, radio, checkbox, initials and signature. The editor shows the document as separate A4 pages. Each page shows the header and footer, and editing the header or footer on one page changes it on every page.
- On a computer or tablet, the template editor shows Get the answers now in the right-hand column, below the selected block settings, with the line or ask AI do it for you. That Helper can talk about the open template, scroll to a clause, and suggest an edit. It applies a change only after the person replies yes. The change is shown slowly on the page, Undo still works, and nothing is saved until Save template. The Helper chat is not shown on a phone, because the screen is too small. Only an Admin or Manager can use it.
- The template toolbar has a Format menu for font, size, text colour, highlight, strikethrough, alignment, line spacing and clear formatting. Format and the other text tools stay grayed out until some text is highlighted. Page break is under Show all in the Insert block panel. Allowed fonts are Liberation Sans, Liberation Serif and Liberation Mono. Add picture puts a JPEG, PNG or GIF on the page (a picture placed in the Header or Footer repeats on every page in the PDF). A template can have at most 20 pictures and at most 50 A4 pages. Import a file on the Templates list turns a Word .docx, text PDF, .txt, .rtf, .odt or .html file (up to 20 MB) into a new template. Pictures from Word, ODT and HTML files are imported up to the picture limit. PDF pictures are left out. Legacy .doc and scanned image-only PDFs are not supported; save as .docx or a text PDF first. Add file in the editor, dragging and dropping a file onto the page, or Attach file in the Helper adds a file to the open template. The Helper asks whether it should go at the cursor or at the end. An Admin can upload a business logo on the Settings tab. Clients see that logo on the signing page. The logo does not count toward the 20 template pictures and is not added to the PDF.
- If someone asks an AI box for a Signing.co.za capability that is not built yet, the reply says Signing.co.za is AI driven, so we move quickly and will add this for you. A short feature request is stored for the operator. Off-topic, abusive and permission questions are not stored.
- ID number, passport, phone and email fields check the format only. They do not verify identity with an outside service.
- In Fill the window or Full screen, Insert block opens in the panel on the right, above the Helper. On a phone it opens at the bottom of the screen. Choose who the block is for at the top: the Business or a client. Then choose Signature, Initials, Text field or Date, or drag that card into the text. Show all lists every other block and lets you create a new block. After you insert a block, its settings open on the right. Press the X or Escape to go back to Template settings or the selected block.
- Initials and signatures are special signing blocks, not ordinary text fields. Insert block lists them in a Signing group, above Input blocks. A new Signature or Initials block floats at the cursor from the start. Existing blocks that were never moved stay in the line of text until someone moves them. If Require initials on every page is ticked, inserting Initials just places a floating initials block at the cursor. If that option is not ticked, the editor asks whether to put initials on every page. Yes ticks Require initials on every page. No places a floating initials block at the cursor.
- Signature and Initials blocks are sized like a signing area. A signature block is 72 mm by 28 mm. An initials block is 40 mm by 18 mm. Staff can drag a signature or initials block in front of the text. The block stays with nearby text when the page reflows. New blocks float from the start. Blocks saved earlier that were never moved keep their inline place until moved. Packages sent before this layout keep the earlier PDF boxes. The settings for a signing box show the type as read-only, plus the label and who fills it in. They do not show Max length, Safe for Auto-Sign or other text-field options. Input blocks stay in the line of text and can switch between compatible text types. A signing box cannot be changed into another type, and a text block cannot be changed into a signature or initials block. The stored field types stay signature and initials. Only signature and initials blocks can float or be dragged. Signer's name and Signer's title are automatic Business blocks. They are filled from the member who actually signs for the Business, with Auto-Sign or with manual Business signing. Nobody types them, and they never turn Auto-Sign off. A Business Full Name block is the signer name. Saving a template does not add a signer title block. Already-sent packages and signed PDFs keep the values they were sent with. The editor shows the chosen signer's name and title when Auto-Sign has one selected, otherwise Signer's name and Signer's title. The public preview does not show those details.
- A package bundles one or more templates into one signing link. A package can include at most 10 agreements. There is no limit on how many packages you send.
- A business can keep at most 100 active templates. Archived templates do not count.

## Template preview links
Status: LIVE. Page: the Templates tab of your business
- A preview link lets anyone see what a saved template looks like, without signing in. They can read it, but they cannot fill it in or sign it.
1. Open your business and choose the Templates tab.
2. Find the saved template and choose Share preview.
3. Copy the preview link (it looks like https://signing.co.za/p/...) and send it to anyone who should see the template.
- Choose Turn off link to stop it working. If you share a preview again later, you get a new link.
- Save a template first before you can share a preview of it.

## Sending a document to sign
Status: LIVE. Page: https://signing.co.za/app
1. Sign in and open your business.
2. Create a package from a template.
3. Fill in any details you already know.
4. Send the package. Signing.co.za creates a short link like https://signing.co.za/s/ followed by 12 characters.
5. Copy the link and share it yourself, for example by WhatsApp or email. Signing.co.za does not send the signing link to the client for you.
- A sender can add a PIN to a signing link. The client then needs the PIN to open it.
- Who can send: an Admin or a Manager can send any package. A Filer or a Clerk can send only packages they made.

## Duplicating a package for a different client
Status: LIVE. Page: https://signing.co.za/app
- Press Duplicate on a package, in the package list, on the package page, or in the Trash. It works for a package in any state: draft, sent, signed, declined, expired or cancelled.
- Enter the new client's name, and email and phone if you want. The boxes start empty. The new package has the same agreements in the same order and the same settings. The original package is not changed.
- Nothing the first client filled in or signed is copied, and the old PIN is never copied. If the original used a PIN, choose a new PIN for the new client.
- Values your team filled in, such as a price or start date, are copied. The next step shows them so you can check them, because they may belong to the first client. A value that still contains the first client's name, email or phone is marked, and must be changed before you confirm.
- Every client must have a name. A duplicate cannot be confirmed or sent while the new client's name is blank or only spaces, and the message says which name is missing.
- No signing link is made until you confirm the check. After that, press Create signing link and share the link yourself.
- If a template changed since the original was sent, choose the wording that was sent or the latest template. If a template was archived, the package cannot be duplicated, because an archived template cannot be used for a new package.
- After one duplicate, press Duplicate for another client to do the next one.
- A package with 2 to 10 clients can be duplicated too. Enter the details of each new client, one card per client, named by role if the template has roles, for example Client 2 (Co-tenant). Each client who had a PIN in the original needs a new PIN. A value that still contains any of the earlier clients' names, emails or phone numbers must be changed before you confirm, unless that client is kept as the same person. You cannot confirm or send while any client's name is blank, and the message says which client. After sending, each new client gets their own signing link, shown with its own Copy link button.
- If you choose the latest template and its number of clients changed since the original was sent, the page tells you and shows one card for each client of the latest template.
- Who can duplicate: the same people who can create a package. Admin, Manager and Filer can use any template. A Clerk can only use templates their job title can use. Someone who cannot see a package cannot duplicate it.
- Developers: POST /v1/businesses/{id}/packages/{pid}/duplicate creates the draft, and POST /v1/businesses/{id}/packages/{pid}/duplicate-check with {"confirm": true} confirms the check. See https://signing.co.za/docs.

## How long a signing link lasts
Status: LIVE.
- The number of days is chosen in this order: the number set on the package, otherwise the number set on the template, otherwise the business setting "Signing links expire after", otherwise 30 days. The longest is 90 days.
- If a package has several templates with their own number, the shortest one is used.
- The days are counted from when the package is sent.
- If a link stopped working because the package was declined, signed, or moved to the Trash, sending again does not help. A declined package needs a new package.
- Resend keeps the same link: if you send a package again, the client gets the same link, and anything they already filled in stays. If that link has expired, the same link gets a new period of the same number of days.
- A package can be sent again only while the client has not finished. A signed, declined or waiting-for-review package cannot be sent again, and neither can a package in the Trash.

## Signing a document you received
Status: LIVE. Page: the signing link you were sent, https://signing.co.za/s/...
1. Open the link in any browser on a phone or computer. You do not need an account.
2. If asked, enter the PIN the sender gave you.
3. Read the document.
4. Choose "I agree to sign electronically".
5. Choose how you will sign: draw on screen, upload a picture, or use a typed cursive style.
6. Fill in any fields asked of you, and apply your initials and signature where asked. You can use "Sign all remaining" and "Apply initials to all remaining".
7. Choose Submit. You see a confirmation that it is signed.
8. After signing, the page offers a quiet link to create an account or sign in if you want to keep the documents you have signed. Signing itself still needs no account.
- If the link has expired, ask the sender to send it again. If the sender says the package was declined or is already signed, sending again will not reopen it. They can send the same link again with a new period.
- If you did not expect the document, do not sign it. Contact the sender.

## After the client signs
Status: LIVE. Page: https://signing.co.za/app
- If the business side must sign too, the document waits for a person to review and sign for the business, unless Business Auto-Sign signs it automatically.
- When everyone has signed, Signing.co.za builds the finished PDF with a signing record on the last page.
- Statuses include draft, sent, half-signed (the client has started), pending review (the client has finished and the business signature is waiting), signed and declined.

## Signing for the business (Review and sign)
Status: LIVE. Page: the Packages tab, then the package
1. When the client has finished, the package shows Review and sign.
2. Open it and read what the client completed.
3. Choose Sign for the business.
- You can sign for the business only if your Specimen is enabled, you have 2FA on, you have saved your Specimen signature, and your job title is one of the template's business signing titles (or you were chosen as the business signer). Your role does not matter.
- The client must have finished before the business can sign.
- Each agreement is signed for the business only by someone allowed on that agreement: the chosen business signer, or a person whose job title is one of that agreement's business signing titles.
- If you are allowed to sign every agreement that still needs the business, one click on Sign for the business signs all of them.
- If agreements need different business signers, for example one needs the HR Manager and another needs the Director, each person signs only their own agreements. The package stays in pending review until every agreement that needs the business is signed, and then the finished PDF is made. Each agreement shows the business signer who signed it.
- The package page lists each agreement that needs the business, whether it is signed and by whom, and who is still needed. If nobody on the team can sign an agreement yet, it says so and names the agreement and the job title or person needed.

## Business Auto-Sign
Status: LIVE. Page: the template editor, tick box "Business Auto-Sign"
- With Business Auto-Sign on, the business signature and initials are applied automatically as soon as the client finishes, with nobody confirming.
- It uses the saved Specimen of an active member whose Specimen is enabled and whose job title matches the template's business signing title (or the chosen business signer).
- When Auto-Sign is on, the template should name one person in Who signs for the business (companySignerId). Auto-Sign uses only that person's Specimen. If that person can no longer sign, the package waits for review and does not silently use someone else. Older templates and API calls that only set signing titles still work: if exactly one member qualifies, that member signs; if several qualify, pick one person in the template.
- A Manager or Admin can choose another member as the Auto-Sign signer. Specimen images stay private: a member can see their own Specimen. The editor shows the chosen person's signature only when the signed-in member is that person. The public preview and the client never see a Specimen before Auto-Sign happens.
- If a client field that is not marked "Safe for Auto-Sign" is left open for the client to fill in, Auto-Sign is switched off for that package, and a person signs for the business after review instead. If this block is not ticked, automatic signing still happens when your own staff fill it in and lock it before sending. If it is left open for the client and is not locked, the agreement waits for the business to review it instead of being signed automatically. Leave it unticked if the client could type something that changes the meaning of the document. Clients cannot set or clear a lock.
- If no matching enabled Specimen is found, the package waits for review.
- In a package with several agreements, every agreement that needs the business (a business signature or initials) must have Business Auto-Sign on. If one of them does not, the package is not signed automatically, and a person reviews and signs for the business after the client signs. An agreement that needs nothing from the business does not stop Auto-Sign.
- One person must be allowed to sign for the business on every agreement that needs the business: an active member with an enabled, saved Specimen who is the chosen business signer, or whose job title is one of that agreement's business signing titles. If no single person can sign all of them, or the agreements choose different business signers, the package waits for review.
- If a required business box is empty, Auto-Sign is off for that package. Optional business boxes may stay empty, and a business date that fills in the signing date counts as filled.
- A package that was already sent is checked again against the agreements as they were when it was sent, so a mixed package sent earlier also waits for review.

## Declining a package
Status: LIVE. Page: the package in your business
- The person who created the package, an Admin or a Manager can decline a package, with a reason.
- Only a package that was sent and is not finished can be declined: sent, half-signed, or waiting for business review.
- A signed package cannot be declined. A draft has not been sent, so move it to the Trash instead. A package in the Trash cannot be declined.
- After a decline, the signing link shows that the agreement was declined, and the package cannot be sent again. Create a new package instead.

## Finished PDFs and the signing record
- A sealed PDF usually means a PDF that is locked so any later change can be detected. On Signing.co.za the finished PDF has a signing record on its last page, but it is not locked with a certificate seal yet.
Status: LIVE. Page: https://signing.co.za/features
- When everyone has signed, Signing.co.za makes the finished PDF on its server. It contains the signed agreement, the client's details, initials and signatures, any business signature, and a signing record on the last page with the SHA-256 fingerprint of the document as sent and the audit trail in South African time.
- Today no certificate seal is applied, and the PDF is not locked, so a PDF reader cannot show whether the file was changed later. A certificate seal is planned and not built yet.

## Clients
Status: LIVE. Page: the Clients tab of your business
- Each business has its own Clients section. Clients from different businesses are always kept separate.
- Everyone you send a signing package to appears in Clients automatically, along with their contact details, any answers they submitted, and links to all their agreements. You can also add a person or company by hand (a name is required).
- Details are flexible: each client can have different fields (company number, passport, birthday, tags, notes). Earlier values are kept in history instead of being overwritten.
- Signatures, initials, PINs, codes and IP addresses are never stored in Clients. Answers are gathered only after a client submits, not from half-typed drafts.
- ID numbers, passport numbers, tax numbers and bank account numbers are masked until someone clicks Show (which logs the view in the client's history), and are never sent to AI.
- Role permissions in Clients (also enforced for API keys acting with their role):
  - Admin: view, search, create, edit, combine, delete (hide), undelete, POPIA export/remove, and undo weekly AI tidy changes for every client.
  - Manager: view, search, create, edit, combine, delete (hide) and POPIA export/remove for every client. Only Admin can undelete hidden clients.
  - Filer: view and search only. Cannot create, edit, combine or delete clients.
  - Clerk: can search, view and pick any active client for a new package, and can create, edit, combine and delete (hide) only clients they created. Existing clients with no recorded creator are not owned by any Clerk. Only Admin can undelete.
- Deleting a client hides it (soft delete) and logs the change in history; an Admin can view hidden clients in the status filter and undelete them. Permanent POPIA removal stays separate (Admin or Manager only), never changes signed agreements or PDFs, and keeps the removed client from returning from older packages.
- When creating a package, any role (including Clerk) can pick a saved client from the Client details search box instead of retyping their name, email and phone.
- AI organizing of client data is off by default for every business, including existing ones, until an Admin of that business opts in. The first time an Admin opens the Clients tab, Signing.co.za asks whether they want it to organize this business's clients. Turning it on means the Admin confirms they have permission from their clients for comparing records, filling missing details from this business's own records, and a simple summary. The same choice is on Settings, and on Clients after the first answer. Only a signed-in Admin of that business can change it. An API key cannot grant this consent. The permission applies only to the current business. Client data is never read from another business and is never sent to an outside shared store. Gemini remains the AI provider. Who turned it on or off, and when, is recorded in the audit trail. While it is off, weekly AI tidy, AI search, AI suggestions, comparing, auto-complete and the summary do not run. Manual client work, ordinary search and collecting clients from packages keep working. While it is on, formatting-only changes, such as fixing email case or name spacing, are applied automatically without approval. The previous value is kept, and an Admin can undo the change from the weekly AI tidy report. A change an Admin undid is not applied again. Changes that alter the actual value stay as suggestions to review. Client details copied into a package are that package's own copy. Later edits, formatting, merges, undo or fill-ins on the client record do not change an existing package, signing page or PDF, whether it is signed or still waiting. Client phone numbers are always stored in international +27 form, whether or not AI organizing is on. A number saved as 082 111 2222 is stored as +27 82 111 2222, and older records are shown in +27 form too. Numbers that cannot be read confidently are kept as entered. Search and duplicate matching find a client from either format. If a non-admin tries a Clients AI feature while it is off, Signing.co.za says an Admin needs to turn it on. Turning it off stops further AI processing right away, including a tidy already queued. Earlier undo still works.
- Weekly AI tidy: once an Admin has turned AI organizing on, once a week Signing.co.za uses its Gemini integration (within the Clients AI daily budget share) to tidy formatting (phone, email, name) and automatically combine clear duplicates such as matching phone numbers. Previous values and merged records are kept reversible so an Admin can undo them. Records are only combined automatically when they share a phone number or email address. Records that appear to be different people (different names or different ID numbers), and pairs only suggested by AI, are flagged in the report instead of combined. If an Admin undoes a change, the weekly tidy does not make that change again. A compact report shows at the top of the Clients tab covering only the clients the current user can see.

## Audit trail and deleting documents
Status: LIVE. Page: https://signing.co.za/app
- Every view, signature and download is recorded in an audit trail that cannot be edited.
- Unsigned packages can go to Trash and are kept for a retention period set by the Admin, 12 months by default. An Admin can restore them during that time.
- Once at least one person has finished signing, the package is kept forever and cannot be moved to Trash. Signed packages are kept forever for the business and for the people who signed them.
- A signed-in person can open Signed documents at https://signing.co.za/app/signed to see every document they signed as a client with the verified email or WhatsApp number on their account, including documents signed before the account existed. Business signatures, including Auto-Sign, stay in the business workspace and are not listed there. They can download the finished signed PDF. These copies cannot be deleted.

## API keys and developers
Status: LIVE, except webhook delivery. Page: https://signing.co.za/docs
- REST API: https://s.thought.bz with an API key sent as Authorization: Bearer sk_... An Admin creates API keys on the API Keys tab of the business. A business can have at most 10 active API keys. API key traffic is limited to 200 calls a minute for the business. The signed-in website is not limited that way.
- An Admin chooses a role and job title for each key. The key can do what that role can do in that one business. API keys cannot manage other API keys.
- Rename a key: on the API Keys tab, choose Rename next to the key, type the new name and save. Only an Admin can rename keys.
- An API key can sign for the business through the API, using the saved signature of the person who owns the key, without that person confirming. This works only if that person's Specimen is enabled, they have 2FA on, and the owner's current job title is allowed on the agreement. The job title stored on the key is not used for this. The key signs only the agreements its owner is allowed to sign, and the package finishes when every agreement that needs the business is signed.
- embed.js opens a signing link inside another website: https://signing.co.za/embed.js
- Handing the API to your AI: the Signing.co.za API works well with AI assistants such as ChatGPT, Claude or Gemini. A person only needs to do three things, and their AI can do the rest:
  1. Sign up at https://signing.co.za/signup (sign-up needs an invitation code) and create a business, or sign in if they already have one.
  2. Create an API key: an Admin opens the business, chooses the API Keys tab, types a Key label, chooses a Permission role and presses Create API key, then copies the sk_ secret, which is shown only once.
  3. Give their AI the API key and the API Reference, either https://signing.co.za/docs.md (Markdown) or https://signing.co.za/openapi.json (OpenAPI 3.1 spec), and tell it what they want done, for example "create a template and send it to this client". The AI can then call the API at https://s.thought.bz with the key as Authorization: Bearer sk_...
- Keep the API key private: share it only with an AI tool the person trusts, and deactivate or delete the key on the API Keys tab if it is ever exposed.
- The Get the answers now button in the bottom right corner can explain these steps too.
- Webhook addresses can be saved, but delivery is not active yet.

## Multiple clients on one agreement or package
- A template can have from 1 to 10 clients (default is 1). Set "How many clients sign?" in the template editor and optionally name each client role (for example Tenant, Co-tenant, Guarantor).
- Each block in the template can belong to the Business, Client 1, or Client 2 up to Client 10. Client blocks are yellow and Business blocks are light blue. Each block shows a small tag: Client or Business. In the API the Business party is still stored as company. You cannot lower the number of clients while a higher client still has blocks in the template; reassign or remove those blocks first.
- A Phone block can choose Phone format in the agreement: As entered, International (+27 82 111 2222) or Local (082 111 2222). In the API this is phoneFormat, international or local. The format is applied when the agreement copy is made. Numbers from other countries always show in international format. Existing templates keep As entered, so a number typed straight into a package stays as typed. A newly added Phone block starts on International. Because saved clients are stored as +27, choose Local if a block should show 082 111 2222. Client details in a package are the package's own copy, so later changes to a client record do not change an existing package, signing page or PDF.
- A package uses the highest client count across the templates you pick. You can save a draft with blank client names, but every client must have a non-blank name before you send the package. Email, phone and PIN are optional.
- When you send a multi-client package, each client gets their own signing link (and optional PIN). Signing.co.za does not email signing links; copy and share each link with the matching client.
- Clients can open their link and sign in any order. Each client sees only the agreements that include them, and sees other clients' filled-in values as read-only (with other clients' ID numbers, phone numbers and emails masked until the final signed PDF is sealed).
- Any client can decline to sign from their link, which stops the package for everyone and records who declined.
- If a client's link expires before they sign, you can resend just that client's link from the Clients card on the package page without affecting clients who already signed.
- Business Auto-Sign waits until the last client finishes signing, and only runs if every agreement needing the business is set to Business Auto-Sign, all content boxes for every client are locked or marked Safe for Auto-Sign, and one business signer qualifies for all of them.

## Security
Status: LIVE. Pages: Settings tab of the business, and https://signing.co.za/app/alerts/{alertId}
- Security is off by default. An Admin or Manager turns it on for the business on the Settings tab, and can add several named checks. A check can watch every template or only chosen templates.
- Watch rules are written in plain English. Security also compares the package with this business's own recent signed documents from the same template. It never compares across businesses.
- When a package is sent, including a package sent through the API, Security reads the document and the values staff entered. A normal result is silent. An out-of-line result creates an alert that names the block or value, why it stood out, and who entered it.
- Each check can alert only (the default), hold the package and pause Business Auto-Sign until an Admin or Manager clears it, pause editing on that template or by that member, or temporarily pause that member's business access. The last Admin cannot be paused. Every alert, action and release is written to the audit trail.
- If AI is unavailable or over budget, sending still works and the skip is recorded. Each business may run 40 Security checks a day. Security shares the daily Gemini budget and does not use the half reserved for the answers box.
- ID, passport, tax and bank numbers are masked before AI sees them. Signatures, initials, PINs, codes and IP addresses are never sent.
- Open alerts show in the workspace. Admins and Managers open https://signing.co.za/app/alerts/{alertId} to see the details, the highlighted snippet, and Clear alert.
- WhatsApp pings for Security stay off until they are switched on. When they are on, Signing.co.za uses the WhatsApp template security_unusual_document_alert in English (UK), language code en_GB. Setup of Security is on the website, not through an API key.

## The answers box
- "Get the answers now" is an AI assistant called Guide. It explains how to use Signing.co.za and can guide you step by step on the page (either showing you each step, or filling safe steps for you while always stopping so you press serious buttons like Send, Sign, Invite, Create API key, or Delete yourself). The corner box cannot see your documents, your account or anyone else's account, and it cannot change anything. In the template editor, on a computer or tablet, the same Helper heading is used for a chat that can read the open template and suggest edits.
- Your question goes to an outside AI provider, Google's Gemini AI service, to write the answer. Email addresses, phone numbers, ID numbers, card numbers, codes, keys and signing links are removed from the question first.
- Signing.co.za keeps a private copy of each question and answer, after those details are removed, to improve Signing.co.za and fix problems. The copy also records the page the question was asked on and whether the answer helped. It never includes your name, email, IP address or account. Under each answer you can choose Yes or No for "Did this help?".
- Please leave out passwords, codes and private details.
- The box is not shown on client signing pages or template preview pages.

## Legal questions
- Signing.co.za is designed for South African electronic agreements under the ECT Act (Act 25 of 2002). Page: https://signing.co.za/whitepaper
- Signing.co.za cannot give legal advice. For questions about whether a document or signature is legally valid in a specific case, speak to an attorney.

## Contact
- Email: sterling@thoughtful.co.za
