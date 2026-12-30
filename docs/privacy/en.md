# Privacy and trust

What we store, who sees it, and how trust and transparency work.

## In short

- Only members of the communities see listings. There is no public storefront, and search engines find nothing.
- Before a deal the seller and the buyer do not see each other's names, unless one invited the other. They see a trust card with numbers instead.
- A Telegram contact is shown only to the two sides, and only after a reservation.
- Moderators cannot read your chats in the app.
- Moderators' decisions go into a journal. An old entry in it cannot be altered unnoticed.
- There is no end-to-end encryption: the server's administrator can technically read everything stored on it.

## What we store

- From Telegram: your id, username, name and the link to your profile photo. Telegram does not give us your phone number.
- Settings: language, currency, your name in the app, whether to show your photo.
- Memberships: role, the date you joined, who invited you and by which invite.
- Listings: text, photos, price, the dates of creation and first publication, earlier prices.
- About each photo: a fingerprint of the picture to find copies, and the camera model and the time it was taken if the file had them. We neither read nor store where it was taken.
- Chats: messages, price offers, and when they were read or accepted.
- Deals, reviews, favourites, waitlists, reports, and warnings, the reason of a ban and a request for deletion if there were any. Also whether you have the “Experienced member” mark.
- What you wrote to the bot and the notifications it sent you, for a short time.
- Sign-in sessions: not the key itself, only its fingerprint.
- In your browser: the sign-in key, language, theme and dismissed hints.

The app does not record IP addresses. Its logs contain no messages or keys; they may contain a user's internal number, for example when data collection is suspected. The hosting or proxy the server runs behind may keep logs of its own.

## What we definitely do not do

We do not ask for or store:

- your phone number, e-mail, passwords, identity documents or card details;
- your contacts or your chats in Telegram: the bot sees only what people write to it;
- where you are or where a photo was taken: coordinates are removed from pictures;
- IP addresses;
- what you searched for and which listings you viewed. To notice data collection, the server remembers views of the last hour, but does not write them to the database. If there are unusually many, only the number is kept.

We do not:

- show advertising or sell data;
- set cookies, or embed counters and advertising trackers;
- give your data to AI services or train them on it;
- recognise faces: photos are compared only with photos of other listings;
- ban people or hide listings automatically.

If you write a phone or card number in a listing or a message yourself, it is stored with the text. Better not to.

All this is true of the app itself. An administrator can change it or add something of their own, so it matters whether you trust them.

## Who sees what

The table is about what the app shows. The server's administrator can also look into the database itself.

| Data | Who sees it |
|---|---|
| A listing | Members of the communities you chose or, if you decide so, of every community on the server |
| Drafts and the archive | Only you |
| A listing hidden by a moderator | You and the community's moderators |
| Earlier prices | Everyone who sees the listing. Prices that only a draft had are not shown |
| Name and photo | You; the moderators and the owner of your community; whoever invited you and the people you invited; the other side of a reservation or a completed deal. The server's administrator sees the name too |
| Trust card | Everyone who sees your listing, chats with you or shares a community with you |
| “Experienced member” mark | Those who view your listing, chat with you or have a deal with you. Only the server's administrator sees the calculation |
| Warnings | You, the moderators of the community where it was given, and the server's administrator |
| Reviews about you | Members of communities you share, and the server's administrator; the author's name is hidden by the same rules |
| Telegram contact | The other side, while the deal is reserved or completed |
| Chats | Only you and the other person |
| Favourites and waitlists | Only you |
| Member list and invitation tree | Moderators, the owner and the server's administrator see all of it. Others see themselves, whoever invited them and the people they invited |
| A report | The community's moderators; they also see the name of whoever reported |

Your name is also seen in three cases:

- your invitation shows it to everybody who has the link;
- every member sees the names of the owner and the rescuers who hold a key to the backups: that shows who can open them;
- if you ask to recover your data on a backup server, the owner and the rescuers see your name and username, to make sure it is you.

## Name and photo

Your Telegram name is shortened to the first name and an initial, such as “Anna K.”. You can change it in the settings, and Telegram will not overwrite it after that.

Your photo is not shown by default. If you turn it on, the server keeps a small copy. If you turn it off, the copy is deleted.

After a cancelled reservation the app hides the contact again. What the other side has already seen or received from the bot cannot be taken back.

## Trust card

It helps you decide whether to deal with a person without revealing who they are. It shows:

- Completed deals: only those both sides confirmed. Deals closed automatically are shown separately, and so are those confirmed by a code in person.
- The share of positive reviews. A review is possible only after a deal.
- How many reservations were cancelled because of this person, and out of how many. Usually these are the ones they cancelled themselves. If a seller raised the price above the agreed one and the buyer refused, the cancellation counts as the seller's.
- Since when they have been in a community you share. It says “Joined recently” while the account is younger than 14 days.
- Who vouched for them: the deals and rating of whoever invited them, without a name.
- Whom they brought in: how many people, with how many deals and violations. Violations are bans, suspensions and hidden listings.

### The “Experienced member” mark

This is an automatically calculated measure of trust. It serves only transparency and trust between members, and does not judge anybody's personality or character. Sellers and buyers with a good record alike get the mark. The server considers:

- completed deals with different people, especially those confirmed by a code in person;
- reviews;
- time on the server, and how the people they invited behave;
- cancellations, warnings and hidden listings: they lower the score, but less and less with time.

Deals and reviews between somebody and the person who invited them do not count. Nobody has the mark in the first 14 days. Suspended and banned people lose it at once.

The mark is shown only in listings, in deals and in the chats about them, to the other side. We do not show it to the member themselves, and do not disclose the exact calculation, so that nobody can game it.

The mark gives no advantages, neither on the server nor in communities: everybody has the same possibilities. **Having no mark does not mean that a member is bad.** They may have joined recently, for example, or bought and sold little so far.

If you do not want such a mark, switch it off in the settings. It is then neither calculated nor shown, and you do not see the marks of others: that is fair to both sides. The rest of the trust card stays visible. You can ask the server's administrator whether you have it and what it consists of: they see the calculation and must answer.

## Invitations and vouching

The only way into a community is an invitation, and the server remembers who brought whom. By inviting somebody you vouch for them: their violations show on your card.

- A moderator can suspend a member together with everyone they brought in, or everyone who came by one link.
- The owner can limit the number of invitations. The limit grows with positive reviews, and drops to zero for a while if somebody you invited is suspended or banned on the server.
- The owner can have moderators approve new members.

## What helps in a deal

- The price is agreed explicitly: one side offers, the other accepts. A new offer reopens the negotiation. The reservation starts from the agreed price, but the seller can enter another. You are then warned, and the reservation can be cancelled. If the price is above what you agreed to, a cancellation in the first 3 days counts as the seller's, not yours.
- Earlier prices are on the chart: it shows if a price was raised before a “discount”. But a seller can delete the listing and create a new one without a history.
- A reserved listing cannot be changed.
- When you meet, the hand-over can be confirmed by a code: the buyer shows it when they have the item, and the seller scans or types it. Never send anybody the code in advance. The app does not need the camera: the phone's own camera reads the QR code.
- Without the code both sides confirm the hand-over. If only one does, the deal closes by itself after a while and is marked so.
- No money goes through the app. Pay in person, when you see the item.

## Protection from scams and data collection

- The server warns about links, card numbers, requests for prepayment and attempts to move the conversation elsewhere. It checks a message on the server itself when showing it, stores no result and blocks nothing.
- In a report, moderators see whether the same photo is in another listing.
- “Photos taken by the seller” appears when all the pictures come from one camera and none is in other sellers' listings. It is a hint, not a guarantee.
- The number of views per minute is limited. If somebody opens unusually many listings and profiles, the moderators of their communities get their name and the number of views, but not what they viewed.

## Moderation and the journal

You can report a listing or a member. A moderator can hide the listing, warn or suspend the member, reinstate them or dismiss the report.

A warning blocks nothing, but lowers the trust in the member. They get the reason at once and see it in the settings. Besides them, the moderators of that community and the server's administrator see the warning, and can take it back.

Every such decision goes into a journal that all members of the community and the server's administrator can read: the date, the action, the reason and the trust numbers at that moment. It has no names or listing titles, unless the moderator wrote them in the reason. A declined request to join is not in the journal.

Only the administrator can ban a person on the whole server, and must give a reason. It goes into the journals of the communities the person was in.

The entries form a chain: each holds a fingerprint of the one before. If an old entry is changed, the chain no longer matches. The server checks it daily and whenever the journal is opened. This does not protect from an administrator who recalculates the whole chain.

## Backup servers

A community may have backup servers in case the main one fails. To recognise people, a backup server always reads the community's settings and journal, and its member list: Telegram id, role, status and who invited whom.

- It can read your profile, listings, deals and reviews only if you pressed “Allow”, and a chat only if both people did.
- It keeps everything else encrypted. Only the key of the owner or a rescuer opens such a copy. They open it when you ask to recover your data, and can then technically read it.
- When a backup server is connected, the bot writes to all members, and new ones learn it before they join. If you have not started the bot, the question waits on the community's page.
- Silence is not consent. You can withdraw it: new data will no longer be sent readable, but the server may have kept what it already received.

## What leaves the server

- Telegram: sign-in and the bot's notifications. These may contain a listing's title, an offered price, the beginning of a message and, after a reservation, the name and contact of the other side. Moderators receive the names of new members and of people who were reported.
- Your browser loads the sign-in script from Telegram's site, so Telegram sees your IP address and may set its own cookies.
- The server fetches exchange rates itself. Nothing about you is sent.
- Backup servers: only what is described above.
- Other known servers learn this server's name and address, but nothing about people or communities.
- The administrator may add a system that monitors the site; ask them if this matters to you.

## How long it is kept

- A sign-in session: up to 30 days.
- Sent notifications: 7 days. Messages to the bot: 30 days.
- Old versions of backup copies: 7 days.
- A deleted listing photo is erased at once, and on backup servers after the next copy and the time above.
- Chats: a year after the listing was closed and the last message, unless the server sets another period. While the listing is open, its chats are kept.
- The mark of a suspension or a ban after the account is deleted: a year, unless the server sets another period.
- Listings, their photos and earlier prices: until you delete them. How long to keep them is up to you.
- Profile, reports, warnings and the “Experienced member” mark: while the account exists. A warning that was taken back no longer counts.
- Deals, reviews about others and the journal: while the server runs. After an account is deleted, deals and reviews stay without the name.

This server's periods are at the top of the page.

## What you can do

- Change your name, show or hide your photo.
- Choose which communities see a listing, archive it or delete it.
- Download an archive of your data in the settings.
- Delete your account in the settings.
- Switch the “Experienced member” mark off.
- Allow or forbid a backup server to read your data.
- Sign out: the session on this device stops working at once.

Deleting a listing erases its description, photos, earlier prices and chats. If it had a deal, the record of it and the title stay: the other side needs them. After a completed deal the chat with the buyer stays too. The title also stays if moderators hid the listing. A reserved listing, or one with an unresolved report, cannot be deleted. A report can put the deletion of the whole account off, but not prevent it.

The archive does not include other people's reports about you or the “Experienced member” mark: ask the server's administrator about them.

## Deleting your account

You choose when: in 7, 14 or 30 days. Your listings are hidden at once, and nobody can reserve anything for you. You cannot post new listings or write either, unless you cancel the deletion. Until that day you can sign in and take everything back.

On that day your profile, the link to Telegram, photos, listings, favourites, answers about backup servers, reviews and reports about you, and the text of your messages are erased. This stays, without your name:

- the record of a deal and the title of the item, for the other side;
- reviews you wrote about others;
- amounts you offered in chats;
- a report of yours, until it is resolved;
- entries of the moderation journal. Your name is not there, unless a moderator wrote it in the reason.

Open reservations must be closed first. The owner of a community with other members first hands it over; a community with nobody else is deleted together with the account.

If you were suspended in a community or banned on the server, a mark stays by which the server will recognise you if you come back. It is a fingerprint of your Telegram id, not the id itself.

If there are unresolved reports about you, we warn you at once. If they are still unresolved on the chosen day, the deletion is put off until the moderators decide, but for 30 days at most. The moderators of the communities where you were reported and the server's administrator learn that you are deleting your account. This is so that nobody can cheat a person and erase the traces at once.

A person banned on the server does not delete the account directly but asks for it: the administrator first checks whether the data is needed to settle a dispute or a fraud. They must answer within a month, and explain a refusal. A deletion scheduled before the ban also waits for their decision.

Your data leaves backup servers with the next copy, and old versions 7 days later. If a backup server is disconnected or does not answer, the deletion will not reach it: write to its administrator. On a server the community has already moved to, delete your account separately.

## Legal bases

- **To make the service work** (contract, Art. 6(1)(b) GDPR): profile, listings, chats, deals, notifications.
- **A legitimate interest** in safety and trust (Art. 6(1)(f)): the trust card, the “Experienced member” mark, invitations, moderation and the journal, photo checks, marks of suspended and banned people, the member list and the encrypted copies on a backup server.
- **Your consent** (Art. 6(1)(a)): showing your photo, and a backup server reading your data. You can withdraw it at any time.

The program takes no decisions that seriously affect you: people suspend, ban and hide. By itself it only limits the number of invitations and views, and sets the “Experienced member” mark.

## Your rights

You can get your data, correct it, delete it, take it to another service, restrict its processing and object to it. The app does most of this; for the rest write to the server's administrator, whose contact is at the top of the page. They must answer within a month.

If your listing was hidden or you were suspended, the bot sends you the reason, if the moderator gave one. If you were banned on the server, the reason comes with the last notification, and you see it when you sign in. You can still download your data then, and ask for its deletion. If you disagree, write to the owner of the community or the server's administrator.

You can also complain to the data protection authority of your country.

Telegram processes data by its own rules and may keep it outside the EU.

## What must not be sold

Please do not sell or buy here anything that is forbidden or restricted by the laws of your country or the other side's. The service does not check items beforehand. The responsibility for such listings and deals lies entirely with those who post and make them.

If you see a forbidden item, report the listing: a moderator can hide it.

## Disclaimer

This service is made for friends and neighbours, and this text was not written by lawyers. We try to follow data protection laws and describe honestly how everything works. If you find a mistake, write to the server's administrator.

The service comes “as is”: we do not promise that it will always be available or free of errors. We take no part in deals: the seller and the buyer answer for the items, the payment and what they agreed on.

This disclaimer does not limit the rights the law gives you.

## Who this service is for

Members aged 18 or over.

Laws differ from country to country. If yours forbids or restricts a service like this, please do not use it. If you decide to use it anyway, you do so at your own risk.

## What this does not protect from

- The server's administrator has access to the database, chats included. On a backup server its administrator can read what you allowed and, together with the owner or a rescuer, the rest. Join communities on servers whose administrators you trust.
- The other person can take a screenshot or pass on your words.
- Trust numbers are a history, not a guarantee.
