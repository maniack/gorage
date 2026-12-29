# Privacy and trust

What we store, who sees it, and how trust and transparency work.

## In short

- Only members of the communities see listings. There is no public storefront, and search engines find nothing.
- Before a deal the seller and the buyer do not see each other's names, unless one invited the other. They see a trust card with numbers instead.
- A Telegram contact is shown only to the two sides, and only after a reservation.
- Moderators cannot read your chats in the app.
- Moderators' decisions go into a journal that cannot be rewritten unnoticed.
- There is no end-to-end encryption: the server's administrator can technically read everything stored on it.

## What we store

- From Telegram: your id, username, name and the link to your profile photo. Telegram does not give us your phone number.
- Settings: language, currency, your name in the app, whether to show your photo.
- Memberships: role, the date you joined, who invited you and by which invite.
- Listings: text, photos, price, the dates of creation and first publication, earlier prices.
- About each photo: a fingerprint of the picture to find copies, and the camera model and the time it was taken if the file had them. We neither read nor store where it was taken.
- Chats: messages, price offers, and when they were read or accepted.
- Deals, reviews, favourites, waitlists and reports.
- Sign-in sessions: not the key itself, only its fingerprint.
- In your browser: the sign-in key, language, theme and dismissed hints. There are no advertising cookies.

The app does not record IP addresses. Its logs contain no messages or keys; they may contain a user's internal number, for example when data collection is suspected. The hosting or proxy the server runs behind may keep logs of its own.

## Who sees what

| Data | Who sees it |
|---|---|
| A listing | Members of the communities you chose or, if you decide so, of every community on the server |
| Drafts and the archive | Only you |
| A listing hidden by a moderator | You and the community's moderators |
| Earlier prices | Everyone who sees the listing. Prices that only a draft had are not shown |
| Name and photo | You; the moderators and the owner of your community; whoever invited you and the people you invited; the other side of a reservation or a completed deal. The server's administrator sees the name too |
| Trust card | Everyone who sees your listing, chats with you or shares a community with you |
| Reviews about you | Members of communities you share, and the server's administrator; the author's name is hidden by the same rules |
| Telegram contact | The other side, while the deal is reserved or completed |
| Chats | Only you and the other person |
| Favourites and waitlists | Only you |
| Member list and invitation tree | Moderators and the owner see all of it. Others see themselves, whoever invited them and the people they invited |
| A report | The community's moderators; they also see the name of whoever reported |

An exception: every member sees the names of the owner and the rescuers who hold a key to the backups. That shows who can open them.

## Name and photo

Your Telegram name is shortened to the first name and an initial, such as “Anna K.”. You can change it in the settings, and Telegram will not overwrite it after that.

Your photo is not shown by default. If you turn it on, the server keeps a small copy. If you turn it off, the copy is deleted.

After a cancelled reservation the app hides the contact again. What the other side has already seen or received from the bot cannot be taken back.

## Trust card

It helps you decide whether to deal with a person without revealing who they are. It shows:

- Completed deals: only those both sides confirmed. Deals closed automatically are shown separately.
- The share of positive reviews. A review is possible only after a deal.
- How many reservations the person cancelled, and out of how many.
- Since when they have been in a community you share. They are marked as a newcomer while the account is younger than 14 days.
- Who vouched for them: the deals and rating of whoever invited them, without a name.
- Whom they brought in: how many people, with how many deals and violations. Violations are bans, suspensions and hidden listings.

## Invitations and vouching

The only way into a community is an invitation, and the server remembers who brought whom. By inviting somebody you vouch for them: their violations show on your card.

- A moderator can suspend a member together with everyone they brought in, or everyone who came by one link.
- The owner can limit the number of invitations. The limit grows with positive reviews, and drops to zero for a while if somebody you invited is banned or suspended.
- The owner can have moderators approve newcomers.

## How a deal is protected

- The price is agreed explicitly: one side offers, the other accepts. A new offer reopens the negotiation.
- Earlier prices are on the chart, so a price cannot be quietly raised before a “discount”.
- A reserved listing cannot be changed.
- Both sides confirm the hand-over. If only one does, the deal closes by itself after a while and is marked so.
- No money goes through the app. Pay in person, when you see the item.

## Protection from scams and data collection

- The server warns about links, card numbers, requests for prepayment and attempts to move the conversation elsewhere. It checks a message on the server itself when showing it, stores no result and blocks nothing.
- In a report, moderators see whether the same photo is in another listing.
- “Photos taken by the seller” appears when all the pictures come from one camera and none is in other sellers' listings. It is a hint, not a guarantee.
- The number of views per minute is limited. If somebody opens unusually many listings and profiles, the moderators of their communities get their name and the number of views, but not what they viewed.

## Moderation and the journal

You can report a listing or a member. A moderator can hide the listing, suspend the member or dismiss the report.

Every such decision goes into a journal that all members of the community can read: the date, the action, the reason and the trust numbers at that moment. It has no names or listing titles, unless the moderator wrote them in the reason.

The entries form a chain: each holds a fingerprint of the one before. If an old entry is changed, the chain no longer matches. The server checks it daily and whenever the journal is opened. This does not protect from an administrator who recalculates the whole chain.

## Backup servers

A community may have backup servers in case the main one fails. To recognise people, a backup server always reads the community's settings and journal, and its member list: Telegram id, role, status and who invited whom.

- It can read your profile, listings, deals and reviews only if you pressed “Allow”, and a chat only if both people did.
- It keeps everything else encrypted. Only the key of the owner or a rescuer opens such a copy.
- Silence is not consent. You can withdraw it: new data will no longer be sent readable, but the server may have kept what it already received.

## What leaves the server

- Telegram: sign-in and the bot's notifications. These may contain a listing's title, an offered price, the beginning of a message and, after a reservation, the name and contact of the other side.
- Your browser loads the sign-in script from Telegram's site, so Telegram sees your IP address.
- The server fetches exchange rates itself. Nothing about you is sent.
- Backup servers: only what is described above.
- Other known servers learn this server's name and address, but nothing about people or communities.
- There is no advertising, and the app does not sell data. The administrator may add a system that monitors the site; ask them if this matters to you.

## How long it is kept

- A sign-in session: up to 30 days.
- Sent notifications: 7 days. Messages to the bot: 30 days.
- Old versions of backup copies: 7 days.
- A deleted listing photo is erased at once, and on backup servers after the next copy and the time above.
- Profile, listings, earlier prices, chats, deals, reviews, reports and the journal: with no time limit, while the server runs.

## What you can do

- Change your name, show or hide your photo.
- Choose which communities see a listing, archive it or delete it.
- Download an archive of your data in the settings.
- Allow or forbid a backup server to read your data.
- Sign out: the session on this device stops working at once.

Deleting a listing erases its description, photos, earlier prices and chats. If it had a deal, the record of it and the title stay: the other side needs them. After a completed deal the chat with the buyer stays too. The title also stays if moderators hid the listing. A reserved listing, or one with an unresolved report, cannot be deleted.

The archive does not include other people's reports about you: ask the server's administrator about them.

There is no button yet to delete your account. Ask the server's administrator, who is responsible for the data kept here.

## What this does not protect from

- The server's administrator has access to the database, chats included. Join communities on servers whose administrators you trust.
- The other person can take a screenshot or pass on your words.
- Trust numbers are a history, not a guarantee.
