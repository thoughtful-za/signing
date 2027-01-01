# Signing.co.za User Guide

This guide explains how to use Signing.co.za, step by step, from creating an account to downloading the signed PDF. It names the exact page, tab and button a person sees.

Human version with screenshots: https://signing.co.za/help
This Markdown version for AI assistants: https://signing.co.za/help.md
API Reference for developers: https://signing.co.za/docs and https://signing.co.za/docs.md
Index for AI agents: https://signing.co.za/llms.txt

Screenshots use made-up sample data, such as Acme Trading (Pty) Ltd and Thabo Mokoena.

## URL map

| Page | URL | What it is |
| --- | --- | --- |
| Home | https://signing.co.za/ | Public home page |
| Features | https://signing.co.za/features | What Signing.co.za does |
| Agreement Library | https://signing.co.za/lib | Free South African agreement guides and templates by category |
| Agreement Library (Markdown) | https://signing.co.za/lib.md | AI-readable catalogue of the library |
| Public business templates | https://signing.co.za/doc/{business} | Published templates a business chose to list publicly |
| Template permalink | https://signing.co.za/doc/{business}/{template} | Read-only template preview with Copy this template |
| Create account | https://signing.co.za/signup | Invitation code, details, email and WhatsApp codes |
| Sign in | https://signing.co.za/login | Password or email magic link |
| Dashboard | https://signing.co.za/app | Your businesses |
| Signed documents | https://signing.co.za/app/signed | Documents you have signed |
| Security and 2FA | https://signing.co.za/app/security | Turn on two-factor authentication |
| Business workspace | https://signing.co.za/app/b/{businessId} | Opens on the Packages tab |
| Packages | https://signing.co.za/app/b/{businessId}?tab=packages | Create, send and track packages |
| Clients | https://signing.co.za/app/b/{businessId}?tab=clients | Saved clients |
| Templates list | https://signing.co.za/app/b/{businessId}?tab=templates | List first, with the Helper guide |
| New template | https://signing.co.za/app/b/{businessId}?tab=templates&template=new | Template editor for a new template |
| One template | https://signing.co.za/app/b/{businessId}?tab=templates&template={templateId} | Template editor |
| Team | https://signing.co.za/app/b/{businessId}?tab=team | Invite people, roles, job titles, Specimen |
| Specimen | https://signing.co.za/app/b/{businessId}?tab=specimen | Saved business signature and initials |
| Title Matcher | https://signing.co.za/app/b/{businessId}?tab=titles | Job title warnings |
| Settings | https://signing.co.za/app/b/{businessId}?tab=settings | Business settings and Security |
| Security alert | https://signing.co.za/app/alerts/{alertId} | Open a Security alert |
| API Keys | https://signing.co.za/app/b/{businessId}?tab=keys | REST API keys |
| Trash | https://signing.co.za/app/b/{businessId}?tab=trash | Deleted packages |
| Client signing | https://signing.co.za/s/{code} | The link a client opens to sign |
| Template preview | https://signing.co.za/p/{token} | Read-only preview, no sign-in |
| User Guide | https://signing.co.za/help | This guide for people |
| Turn on 2FA | https://signing.co.za/help/enable-2fa | Picture guide for 2FA |
| Roles | https://signing.co.za/help/roles | Which role to give someone |
| API Reference | https://signing.co.za/docs | Developer reference |

Workspace tabs: Packages, Clients, Templates, Team, Specimen, Title Matcher, Settings, API Keys, Trash.

## 1. Getting started

You need an invitation code to create an account. If you do not have one, email sterling@thoughtful.co.za. If someone invited you to their business by email, use the link in that email instead.

### Create your account

1. Open https://signing.co.za/signup.
2. Type your Invitation code and press Continue.
3. Fill in Full name (first name and surname), Email address and WhatsApp phone number. A password is optional. You can also sign in with an email link.
4. Press Create account & send codes.
5. Type the code from your email in the Email row and press Verify. Then type the code from WhatsApp in the WhatsApp row and press Verify. If an address or number is wrong, press Edit next to it.

You can ask for at most 5 verification codes or sign-in links an hour, for one email address, one WhatsApp number, or one account. If you ask too often, Signing.co.za tells you when you can try again.

![The Sign up page at signing.co.za/signup](https://signing.co.za/help/shots/signup.png)

### Sign in

1. Open https://signing.co.za/login.
2. Type your email and password, or press Email me a magic link. The link works for 5 minutes. Asking for a magic link does not say whether that email has an account.
3. If 2FA is on, type the 6-digit code from your authenticator app.

### Create your business

Prerequisite: turn on 2FA first. You need it before you can create a business. See section 2.

1. On the Dashboard (https://signing.co.za/app), choose Create business.
2. Type the Business or organisation name and Your job title in this business, then create it. You become the first Admin. One person can belong to at most 10 businesses.
3. Choose Open workspace on the business card.

![A business workspace, opened on the Packages tab](https://signing.co.za/help/shots/workspace-overview.png)

A good order for a new business: turn on 2FA, save and enable your Specimen, invite your team, make a template, then send your first package.

## 2. Specimen and 2FA

### Turn on 2FA

2FA means signing in needs a 6-digit code from an authenticator app, as well as your password or email link. Admin, Manager and Filer roles need 2FA, and so does anyone whose Specimen is enabled.

1. Open https://signing.co.za/app/security, or choose Security in the top bar.
2. Install an authenticator app, scan the QR code, then type the 6 numbers.
3. Save your recovery codes somewhere safe.

Picture guide: https://signing.co.za/help/enable-2fa

### Save your Specimen

A Specimen is your saved signature and initials for one business. When you sign for the business, Signing.co.za places them on the document.

1. Open your business and choose the Specimen tab (?tab=specimen).
2. Under Signature, draw on the white pad, or press Upload signature image to use a PNG or JPG. Press Save signature.
3. Under Initials, draw or upload the first letters of your names, then press Save initials. A typed signature is not used for a Specimen.
4. If you belong to another business, Copy from my other business can reuse a signature or initials saved there.
5. Turn it on: an Admin presses Enable my Specimen on this tab, or Enable Specimen next to the person on the Team tab. Until then the page says "Your Specimen is not enabled for this business yet." You can still save your signature and initials before that.

![The Specimen tab. Signature and initials are saved separately.](https://signing.co.za/help/shots/specimen.png)

A saved signature shows a lock because it cannot be edited in place. To change it, draw or upload a new one and save it. The older version stays in Version history, where you can press Swap back.

## 3. Team and roles

Each person has a role: Admin, Manager, Filer or Clerk. The role decides what they can manage. Their job title decides which templates they can use and which agreements they can sign for the business.

1. Open your business and choose the Team tab (?tab=team).
2. Under Invite a team member, fill in Full name, Work email, Job title and Role, then press Invite member. A business can have at most 100 members, counting people who have not yet accepted an invitation.
3. In the Current team table, an Admin can use Edit next to a person's role or job title, Pause, and Enable Specimen or Disable Specimen. You cannot pause yourself, so Pause is not shown on your own row. Another Admin can pause you if needed.

Role guide: https://signing.co.za/help/roles

The Title Matcher tab (Admin only) warns when a template needs a job title that nobody on the team has, or when that person's Specimen is off.

## 4. Clients

The Clients tab keeps a record of the people and companies you send packages to. Anyone you send a package to is added automatically. Each business has its own Clients list.

1. Open your business and choose the Clients tab (?tab=clients).
2. Use Search clients or the filters to find someone, then select their name to see their details and agreements.
3. To add someone yourself, press Add client, type at least their name, and press Save client.
4. ID, passport, tax and bank numbers stay hidden until you press Show.
5. Permissions by role: Admin can view, search, create, edit, combine, delete (hide) and undelete every client. Manager can view, search, create, edit, combine and delete (hide) clients; only Admin can undelete. Filer can view and search only. Clerk can search, view and pick any client for a new package, and can create, edit, combine and delete (hide) only clients they created.
6. AI organizing of client data is off until an Admin of that business turns it on. When an Admin first opens the Clients tab, Signing.co.za asks whether they want it to organize this business's clients. Turning it on means the Admin confirms they have permission from their clients for this processing, which covers comparing records, filling missing details from this business's own records, and a simple summary. The same choice is on the Settings tab, and on the Clients tab after the first answer. Only a signed-in Admin can change it. An API key cannot grant this consent. The choice applies only to the current business. While it is off, weekly AI tidy, AI search, AI suggestions, comparing, auto-complete and the summary do not run. Manual client work, ordinary search, and collecting clients from packages keep working. While it is on, formatting-only changes, such as fixing email case or name spacing, are applied automatically without approval. The previous value is kept, and an Admin can undo the change from the weekly AI tidy report. A change an Admin undid is not applied again. Changes that alter the actual value stay as suggestions to review. Client details copied into a package are that package's own copy. Later edits, formatting, merges, undo or fill-ins on the client record do not change an existing package, signing page or PDF, whether it is signed or still waiting. Client phone numbers are always stored in international +27 form, whether or not AI organizing is on. A number saved as 082 111 2222 is stored as +27 82 111 2222, and older records are shown in +27 form too. Numbers that cannot be read confidently are kept as entered. Search and duplicate matching find a client from either format. If a non-admin tries an AI Clients feature while it is off, Signing.co.za says an Admin needs to turn it on.
7. Weekly AI tidy: once an Admin has turned AI organizing on, once a week AI tidies formatting and combines clear duplicates (such as the same phone number) automatically, keeping previous values and merged records reversible so an Admin can undo them. The weekly tidy does not use the business's daily AI request allowance. Records are only combined automatically when they share a phone number or email address. Records that appear to be different people (such as different names or ID numbers), and pairs only suggested by AI, are flagged in the top report instead of combined. If an Admin undoes a change, the weekly tidy does not make that change again. Turning the setting off stops further AI processing right away, including a tidy already queued. Earlier undo still works. The report at the top of the Clients tab only covers the clients the current user can see.

![The Clients tab, with the weekly AI tidy report at the top, suggestions, search, and the client list. Select a client on the left to see their details.](https://signing.co.za/help/shots/clients.png)

## 5. Templates

A template is a reusable agreement. It holds the standard wording plus the boxes where people fill in details, initial or sign. The Templates tab shows the list of templates first.

### Find and open a template

1. Open your business and choose the Templates tab (?tab=templates).
2. Templates are listed under Document templates. If there are more than five, use Find a template to search by name.
3. Select a template, or Open, to see its details and editor. Press Back to templates to return to the list.

In the list, a green tick with Auto-sign means the business signs that template automatically once the client signs. A green tick with Preview means the template's preview link is on. If a tick is not shown, that setting is off.
4. The Helper guide beside the list explains what a template is, how to create one, and how AI can help.

![The Templates tab shows the list first, with the Helper guide beside it.](https://signing.co.za/help/shots/templates-list.png)

### Create or edit a template

1. Press + New template. Only an Admin or Manager can make or edit templates. The Templates list shows Draft or Published.
2. Type a Template name in Template settings on the right. In Fill the window or Full screen, press Hide settings to hide them and Show settings to bring them back. The normal view always shows Template settings. In Fill the window or Full screen, drag the bar between the document and the settings column to change the width. The browser remembers that width for those two views. The normal view keeps its usual layout. Double-click the bar to restore the default width.
3. Click into a white A4 page and type or paste the agreement. The editor shows the document as separate A4 pages, like print layout. Each page shows the header at the top and the footer at the bottom. If you edit the header or footer on one page, every page updates. A page number is shown when the PDF would print one. The toolbar has Document and HTML code views, bold, italic, underline, lists, alignment, Table and Insert block. Highlight some text first in the header, document or footer before you use bold, italic, underline, Style, lists or the text tools in Format. Until then those controls stay grayed out and say Highlight some text first. A plain cursor with nothing highlighted is not enough.
4. Template settings end with How many clients sign? and Save template. Add blocks from Insert block while editing. Client blocks are yellow and Business blocks are light blue. A newly added Business block is named with Business in front, for example Business Signature. Blocks already saved keep their names.
   For a Phone block, Phone format in the agreement chooses how the number is shown: As entered, International (+27 82 111 2222) or Local (082 111 2222). Numbers from other countries always show in international format. Existing templates keep As entered, so a number typed straight into a package stays as typed. A newly added Phone block starts on International. Because saved clients are stored as +27, choose Local if a block should show 082 111 2222. The format is applied when the agreement copy is made, and later changes to a client record do not change agreements already made.
5. Click where the block should go, then choose Insert block and pick the block. In Fill the window or Full screen, Insert block opens in the panel on the right, above the Helper. On a phone it opens at the bottom of the screen. Choose who the block is for at the top: the Business or a client. Then choose Signature, Initials, Text field or Date, or drag that card into the text. Show all lists every other block and lets you create a new block. After you insert a block, its settings open on the right. Press the X or Escape to go back to Template settings or the selected block. To make a new block without leaving the editor, choose Insert block, then Show all, then Create a new block. Pick the block type and who fills it in (the Business or a client), give it a name, and press Enter or Add block. Escape cancels. The new block is placed at the cursor and added to the template block list, with the same types, parties and default settings. If the template has no blocks yet, Insert block opens Create a new block. Undo removes the new block. Press Save template to keep it.
- The normal template view is for checking. The document cannot be typed in there, and the insert, formatting, undo and HTML code buttons are hidden. Press Fill the window or Full screen to edit. A new template opens ready to edit. Template settings stay editable in the normal view. If you click a block there, only that block's details are shown, and they cannot be changed. Template settings are hidden until you close the block. Remove is hidden. The Helper is not shown in this view. On a phone you can still edit in the normal view.
- While you are editing, the right column shows Template settings when no block is selected, with the Helper below. Click a block to see only that block's settings. Template settings come back when you close the block. The title is the block name, and the small X closes it. Remove stays inside the settings. Remove takes the block out of the document and out of the template block list. Undo puts it back. To use the keyboard, click a block and press Delete (or Backspace on a Mac). Both the Delete key and the red Remove button ask you to confirm first. Press Enter to remove the block or Escape to cancel.
- Each block shows who fills it in and its type, for example Client/Text, Client/Date or Business/Multiline. A Date block set to Signing day shows Client/Signing day or Business/Signing day.
- In a selected block's settings you can change the type within the same kind of block. Text-like blocks can switch between Short Text, Multi-line Text, Full Name, Location, Email, Phone, Number, ID / Passport and Date. Dropdown and Radio can switch between each other. Checkbox, Initials and Signature keep their type. A text block cannot become a signature or initials.
- When you insert, the cursor is marked Inserts here. If the cursor is not visible, or there is no cursor, nothing is inserted. Click in the document where you want the new item first. To move the cursor, drag the orange Inserts here label to another place in the page body. Hints close by themselves after a few seconds, or you can close one with its X. To see help hints again, open your account menu and choose Show hints again.
- Table opens a grid like Word. Move across the squares to choose the size, shown above the grid as columns x rows, then click to insert. You can also type Rows and Columns and press Insert.
- Indent and Outdent move the paragraph left or right, including a paragraph that contains a Multi-line Text block. A Multi-line Text block shows a taller border across several lines, so you can see where it begins and ends. It stays in the text.
- Create a new block shows the settings for the chosen type, such as choices for Dropdown and Radio, Signing day for Date, phone format for Phone, and max length.
- Signing day fills in the date that block's own party signs, in the business time zone or South African time. The signer does not type it.
- Save template is green when there are unsaved changes, including a new template, and gray when everything is saved.
6. Click a block in the document to select it and open its settings on the right. In Fill the window, those settings sit beside the document, above the Helper on a smaller screen. On a phone they open at the bottom. You can then change the label, who fills it in, and the other block settings. Close them with Close or Escape. On a keyboard, Tab to the block and press Enter. The ? next to Safe for Auto-Sign explains that setting. In the template editor, an input block marked Safe for Auto-Sign has a solid green outline. That outline is only in the editor.
- Under Show all, Insert block lists Signing blocks separately from Input blocks. A new Signature or Initials block floats at the cursor. The Signing section always offers initials, even for an imported template that has none: if the Business or a client has no initials block yet, choose Business initials, Client initials or, for example, Client 2 initials to add one at the cursor. Use this to add extra initials next to special terms. A new template starts with the Signature and Initials blocks for the client, which wait in the signing section at the end until you place them. If you insert your own client Signature or Initials while the matching starting block is not in the document, the starting block is removed so the client is not asked twice. A starting block that you placed in the document stays. If Require initials on every page is already ticked, inserting Initials just places that floating block. If it is not ticked, the editor asks Put initials on every page? Yes ticks that option. No places a floating Initials block at the cursor.
- Signature and Initials are signing boxes. They are larger than ordinary blocks, and a signature is larger than initials. Drag one to place it in front of the text. It stays with nearby text if the page reflows. Blocks that were never dragged stay in the line of text. In the normal view they cannot be dragged.
- Signer's name and Signer's title are automatic Business blocks. They stay in the line of text and are filled from the person who signs for the Business. Saving a template does not add a signer title block. A Business Full Name block is treated as the signer name. Packages already sent keep the values they were sent with.
7. Under Job titles, pick Viewable by job title(s) and Signing job title(s) from the titles on your team. If none is picked, Viewable shows Everyone. The ? next to Job titles explains both. Template settings are grouped as Job titles, Signing, Initials and Other. Tick Business Auto-Sign if the business signature should be added automatically once the client signs. When Auto-Sign is on, choose Who signs for the business.
8. If more than one client signs, set How many clients sign? (1 to 10) and optionally name each role under Client role names (optional).
9. Press Save template to keep a draft. A draft cannot be used for a new package. Press Publish when the template is ready. Publish checks that the document is not empty, that each client has a signature block, that there is a Business signature block, and that no block belongs to a client beyond How many clients sign?. The starting Signature, Initials and Business signature blocks count even before you place them. If Publish finds a problem, it lists what to fix and does not publish. Press the X at the top right of that list to close it. Pressing Publish again checks the template again. A published template cannot be edited. The notice and, for an Admin or Manager, the Unpublish button are at the top left of the editor. In the normal view, a green Published label or an amber Not published label appears before Fill the window and Full screen. Press Unpublish to turn it back into a draft, then make the changes and publish it again. Packages already sent keep the document they were sent with.

On a computer or tablet, the Fill the window button is highlighted the first time, with a Helper tip suggesting you use Fill the window to edit. Tap elsewhere, press the button, or press Esc to close the tip. It is not shown again in that browser.

Fill the window opens the editor like a word processor: the toolbar runs across the top, and a Pages list on the left shows a small preview of each A4 page of the document. Choose a page to jump to it. The page you are on is highlighted. The pages in the list are the same pages shown in the editor. Click a block to select it. Its settings open in the editor so you can edit that block without leaving Fill the window.

On a computer or tablet, while you are editing, the template editor also shows Get the answers now, with the line or ask AI do it for you. That is the Helper. You can keep talking to it about the open template. It can scroll to a clause and point at it. If it suggests a change, reply yes to apply it, or no to leave the page as it is. The Helper sits in the right-hand column, below the selected block settings. The change is shown slowly on the page so you can see where it happened. Undo still works. The change is not saved until you press Save template. The Helper is not shown on a phone, because the screen is too small.

The toolbar has a Format menu for font, size, text colour, highlight, strikethrough, alignment, line spacing, and clear formatting. Highlight some text first to use those text tools. Page break is under Show all in the Insert block panel, so you can still start a new page when nothing is highlighted. After you apply formatting, the same text stays highlighted so you can make another change. You can also ask the Helper to centre headings, make a clause bold, highlight a line, or tidy the whole contract. Choose Add picture to put a JPEG, PNG or GIF on the page, such as a company logo. Click the picture to make it smaller or larger, or to line it up on the left, centre or right. A picture placed in the Header or Footer repeats on every page in the PDF. A template can have at most 20 pictures and at most 50 A4 pages. A business can keep at most 100 active templates. Archived templates do not use that allowance. The Helper and Clients AI share 100 AI requests a day for the business. Choose Import a file on the Templates list to turn a Word .docx, text PDF, text, RTF, ODT or HTML file (up to 20 MB) into a new template. Pictures from Word, ODT and HTML files come in up to that picture limit. If some pictures are left out, Signing.co.za tells you. Pictures in a PDF are left out. Legacy Word .doc files and scanned image-only PDFs need to be saved as .docx or a text PDF first. In the editor, use Add file, drag and drop a file onto the page, or use Attach file in the Helper to add a file into the open template. When the Helper is on screen, an imported file is sent to the Helper, which proposes a ready-to-sign version with parties, fill-in blocks, signatures and initials. Nothing on the page changes until you reply yes, and nothing is saved until you press Save template. If the Helper cannot propose blocks, the imported text is kept so you can add blocks yourself. If the PDF is a fillable form, Signing.co.za reads its form fields directly and makes each one a block at the same place in the text: text boxes become text blocks, tick boxes become checkbox blocks, radio buttons become one radio block with its options, dropdown and list boxes become dropdown blocks with their options, date fields become date blocks, and signature fields become signature or initials blocks. Signing.co.za cleans up the labels, turns Signed at and similar place fields into place blocks, and sets the date next to the signing place or signature to fill in on the signing day. Separate day, month and year fields for the same date on one line, including a century part such as 20__, are combined into one date block, and the Helper says how many fields were combined. The Helper tells you how many form fields it found and how many it added, for example 18 form fields found, 18 added, and does not suggest the template if any form field could not be placed. PDFs without form fields are still converted from their text. On a phone the imported text is added directly. The Helper will ask whether it should go at the cursor or at the end. If you ask for something Signing.co.za can't do yet, we record a short feature request and tell you that because this is AI driven, we move quickly and will add it for you. If a template is over the page or picture limit, Signing.co.za says how many pages or pictures it has and does not cut the document. You can write what limit you would want.

On a phone, the editor shows a note suggesting you do not use a phone for editing and use a computer or tablet instead. It is only a suggestion, and you can still edit on the phone. In Fill the window on a phone, the Pages list is a narrow strip that you can close. There is no Helper chat on a phone.

![A template opened in Fill the window. The toolbar is across the top, the Pages list on the left shows a small preview of each A4 page, and the document is shown as separate white pages with the header and footer on each page. The Insert block panel is on the right, above the Helper.](https://signing.co.za/help/shots/template-editor.png)

If a yellow warning says the template uses a code such as {{client_name}} but has no block with that name, add the block or remove the code. A package cannot be sent while a code has no matching block.

### Review comments and template versions

1. Turn on **Allow comments** in **Template settings** (off by default) to let any signed-in Signing.co.za user who has the preview link (`/p/{token}`) or permalink (`/doc/{business}/{template}`) leave comments or wording suggestions. Visitors who are not signed in see **Sign in to comment**.
2. Reviewers can highlight words or lines to anchor a comment or wording suggestion, or comment on the whole document, and reply to threads.
3. In the template editor's right-most panel, open the **Comments** tab to review threads, reply, resolve comments, or **Accept**, **Reword**, or **Reject** each wording suggestion (every decision is recorded in the immutable audit log). Unpublish the template first before applying wording changes.
4. Next to **Save template**, press **Save as new version** to save a numbered snapshot. Signing.co.za shows the edited portion, pre-selects **Minor** (for wording edits, such as `v1.1`) or **Major** (when blocks, parties, or sections changed, such as `v2.0`), and prefills the version label field so you can keep it or type your own unique label (up to 30 characters) plus an optional note. Existing templates start at `v1.0`.
5. Open the version tab in the right-most panel to view earlier versions, compare a version against the current draft, or restore an earlier version as a new version. Publishing pins the current version, and packages already sent keep the version they were sent with.

### Share a preview, or archive a template

1. Open the saved template. Under Share a preview, press Share preview, then Copy. The link looks like https://signing.co.za/p/{token}. Anyone with the link can read the template, but cannot fill it in or sign it.
2. Press Turn off link to stop the preview link working.
3. To retire a template, press Archive template and confirm. It moves to Archived in the list. Open it and press Unarchive template to use it again.

## 6. Packages and sending

A package bundles one or more templates into a signing link for a client. A package can include at most 10 agreements. There is no limit on how many packages you send, and signed files are kept. Signing.co.za does not send the link for you. You copy it and share it yourself, for example by WhatsApp or email.

1. Open your business. The Packages tab opens first (?tab=packages).
2. Under Create a signing package, type a Package name.
3. Under Templates visible to your job title, tick one or more templates.
4. Under Client details, use Pick an existing client (optional) to search saved clients, or type the Full name, Email (optional) and Phone (optional).
5. To protect the link, type a PIN (optional) and give the PIN to the client separately.
6. Choose how long the link lasts under Signing links expire after, or leave Use the template or business setting ticked.
7. Press Draft package. The draft package page opens.
8. On the draft, fill in any client or Business blocks that should be set before the client sees the document. If a client block is not marked Safe for Auto-Sign, automatic signing still happens when your own staff fill it in and lock it before sending. If it is left open for the client and is not locked, the agreement waits for the business to review it instead of being signed automatically. The page shows whether Auto-Sign will be on. Then add the client name and press Create signing link. Copy and share the link (https://signing.co.za/s/{code}).

![The Packages tab: make a draft, then create the signing link.](https://signing.co.za/help/shots/packages-new.png)

- More than one agreement: tick several templates. They go into one package.
- 2 to 10 clients: you get one card per client. Each client needs a name before you create the links, and each client gets their own link.
- Send the same package to someone else: press Duplicate, enter the new client's details, check the copied details, then create the new link.
- Follow progress: press Open next to a package to see who has signed, copy or resend links, download PDFs and read the audit trail.
- Business signature: if the business must sign and Business Auto-Sign did not sign, the package shows Review and sign. Open it, read it, tick the confirmation box and press Confirm and sign. You need an enabled Specimen, 2FA, and a job title that the template allows to sign for the business.

## 7. How clients sign

Clients do not need an account. They open the signing link in any browser on a phone or computer.

1. Open the link, for example https://signing.co.za/s/{code}.
2. If asked, type the PIN from the sender and press Unlock document.
3. Read the agreement. Select each highlighted box to fill it in.
4. Select Sign here or Initial here. In Add your signature, choose Draw, Upload or Typed. Apply signature to all remaining and Apply initials to all remaining fill the rest in one go.
5. Tick I have read this agreement and I agree to sign it electronically under the South African Electronic Communications and Transactions Act (Act 25 of 2002).
6. Press Submit signed agreement. When everything is signed, the client can open or download the signed PDF.
7. After signing, the page offers a quiet link to create an account or sign in, if you want to keep the documents you have signed. Signing itself still needs no account.

![What the client sees when they open a signing link.](https://signing.co.za/help/shots/client-sign.png)

If the link has expired, the client can ask the sender to send it again. The sender can send the same link again with a new expiry period.

## 8. API keys and automation

An API key lets software, or an AI tool, work with one business through the Signing.co.za API. Only an Admin can manage API keys. A business can have at most 10 active API keys. API key traffic is limited to 200 calls a minute for the business. The signed-in website is not limited that way.

1. Open your business and choose the API Keys tab (?tab=keys).
2. Under REST API keys, type a Key label, choose a Permission role, and press Create API key.
3. Copy the secret straight away. It is shown only once.
4. In Your API keys, you can rename, deactivate or delete a key.

An API key can sign for the business through the API, using the saved signature of the Admin who created it, if that person's Specimen is enabled, they have 2FA on, and their job title is allowed on the agreement. Webhook addresses can be saved, but webhooks are not delivered yet.

Every endpoint is in the API Reference: https://signing.co.za/docs and https://signing.co.za/docs.md.

## Free usage limits

Signing.co.za is free to use. These limits keep the service fair:

- 100 active templates per business. Archived templates do not count.
- 100 members per business, including pending invitations.
- 10 businesses per person.
- 10 active API keys per business.
- 200 API calls a minute per business for API key traffic.
- 5 verification codes or sign-in links an hour.
- 100 AI requests a day per business, shared by the template Helper and Clients AI.
- 10 agreements per package.

There is no limit on clients or on packages sent. Signed files are kept. If a business already has more than a limit, it keeps what it has. Only new additions are blocked. When a business limit is reached, Signing.co.za asks you to slow down and lets you say what limit and monthly cost would suit you. A power-up package is being considered, but it is not available yet.

## 8a. Signed documents

If you create an account, or you already have one, open Signed documents at https://signing.co.za/app/signed. The list shows every document you signed as a client with the verified email or WhatsApp number on your account, including documents you signed before you created the account. Documents you signed for a business as a business signer, including Auto-Sign, stay in that business workspace and are not listed here. You can open a document and download the finished signed PDF. These copies stay there and cannot be deleted. A package with several clients shows only the agreements you were part of.

## 9. Settings, Trash and help

### Security

Security is off until an Admin or Manager turns it on. On Settings, press Turn Security on. Add a named check, write the watch rules in plain English, choose the response, and optionally pick templates. When a package is sent, Security reads it. A normal result is silent. An out-of-line result shows in the workspace. Open https://signing.co.za/app/alerts/{alertId} to see the highlighted snippet and press Clear alert. The default response is alert only. A check can instead hold the package, pause editing, or temporarily pause the member's business access. The last Admin is never paused. If Security cannot run, sending still works. Each business may run 40 Security checks a day.

### Settings

On the Settings tab, an Admin can tick Require 2FA for all members, set Signing links expire after (1 to 90 days) and Deleted-document retention (months), then press Save settings. Retention applies only to unsigned packages in Trash. Signed packages are kept forever and cannot be deleted. An Admin can also upload, replace or remove the business logo. Clients see that logo on the signing page. The logo is not added to the PDF. You can still add the same logo to a template with Add picture. An Admin can also turn AI organizing of client data on or off for this business. Turning it on asks the Admin to confirm they have permission from their clients.

### Trash

Unsigned packages moved to Trash appear on the Trash tab. An Admin can press Restore to bring one back. Duplicate also works from Trash. Once at least one person has finished signing, the package is kept forever and cannot be moved to Trash. A client who only placed a signature or initials and did not finish does not lock the package.

### Get the answers now

Get the answers now is the help button in the corner of the page. Type a question such as "How do I send a package?". It explains the steps, and can show each step on the page ("show me") or do the safe steps for you ("do it for me"). It always stops before serious buttons such as Send, Sign or Delete, so the person presses those.

### Your account

Choose your name in the top right to open Profile, Security & 2FA or Active sessions.

Active sessions (https://signing.co.za/app/sessions) lists the devices signed in to your account. Each device shows its browser and system, for example Chrome on Windows, and whether it is a computer browser, mobile browser, tablet browser or app. Sign-ins from the same browser are shown as one device, with the latest activity and the number of sign-ins. Open the sign-in count to see each sign-in. This device marks the browser you are using now. Log out ends every sign-in on that device. Devices are sorted with the most recently active first. Signing in again in the same browser replaces that browser's earlier sign-in, so it does not add another one.

## Common questions

### Why can't I send a package?

- Every client needs a name before you create the signing link.
- A Filer or Clerk can send only packages they made.
- If the template shows a warning about a code with no matching block, fix the template first.
- A package that is signed, declined, waiting for the business signature, or in the Trash cannot be sent again.

### Why did the business signature not happen automatically?

- Business Auto-Sign must be ticked on every agreement that needs the business.
- If a client block is not marked Safe for Auto-Sign, automatic signing still happens when your own staff fill it in and lock it before sending. If it is left open for the client and is not locked, the agreement waits for the business to review it instead of being signed automatically. Leave it unticked if the client could type something that changes the meaning of the document. In the template editor, a ticked input block has a solid green outline.
- One person must be able to sign all the agreements that need the business, with an enabled Specimen and a matching job title.

### Why is my Specimen not used?

It may not be enabled yet. An Admin enables it on the Specimen tab or the Team tab, and 2FA must be on. You can save your signature and initials before it is enabled.

### Why did a warning about a code appear in the template?

The document contains a code such as {{client_name}} that does not match any block. Add the block with Insert block, or remove the code. Otherwise the code would print as plain text, so sending is blocked.

Still stuck? Email sterling@thoughtful.co.za.


## Free Agreement Library and template permalinks

1. Open [Agreement Library](https://signing.co.za/lib) (or click **Start from a free sample** when your Templates list is empty).
2. Browse by category (`/lib/<category>`) or search by keyword. Each entry opens a guide at `/lib/<category>/<doc>` explaining when to use it, South African legal context, and the original vs signable template comparison.
3. Click **Copy this template** (or **Sign in to copy this template** if signed out) to copy the published template into your business as an unpublished draft and open it in the editor. Remove the top library notice block once you have checked the wording for your situation, then publish.
4. Every published template in your business gets a private read-only link (`/doc/<id>`). Anyone with the link can view and copy a published template.
5. An Admin can claim a **Business handle** in **Business settings** (`/doc/<business>`). Changing a handle automatically redirects the old handle.
6. In **Template settings**, a Manager or Admin can set a **Template handle** to create a permalink (`/doc/<business>/<template>`), copy the link with **Copy link**, and turn **List on public profile** on or off once both handles are set.

### Handle rules and public icons

- Type capital letters if you like: Signing.co.za changes the handle to lowercase. Handles can only use the letters a-z, the numbers 0-9 and dashes (-).
- A handle must start with a letter. It can't start or end with a dash, and it can't contain two dashes in a row.
- A handle must be at least 6 characters. The maximum is 100 characters or the length of the full business or template name, whichever is smaller.
- Short handles (under 6 characters) are premium and coming soon. Users can't claim them now.
- A business handle must be unique across the whole of Signing.co.za. A template handle only has to be unique within its own business, so two different businesses can use the same template handle.
- If a handle is already taken or breaks a rule, a message appears under the handle field and says what to change.
- When you change a business or template handle, the old link redirects permanently to the new one. The old handle stays reserved for the same business or template.
- A small globe next to a business means it has a public address. A globe next to a template means the template has a permalink and is publicly listed. Hover over the globe to see the address.
