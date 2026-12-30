# Assessment of the data processing

An internal document of the server's administrator. The app does not show it. It explains why the service needs each kind of data, why less would not do, and what keeps it from harming anybody. The [policy](en.md) tells members the same in plain words.

This is a template, and it was not written by lawyers. It describes the app with its default settings. Fill in your part, check that everything is true of your server, and read it again once a year and after updates.

| | |
|---|---|
| Server | *address* |
| Answers for the data | *name, contact* |
| Who uses it | *for example: residents of a building and their friends, about 60 people* |
| Where the server is, who hosts it | *country, company; is there a data processing agreement* |
| Date, checked by | *date, name* |

## 1. What the service is for

It is a garage sale among one's own: neighbours, friends and acquaintances. It simplifies what people already do in group chats: give away, sell or swap things they no longer need.

- **Members are connected.** The only way in is an invitation, and whoever invites vouches for the person. In larger communities not everybody knows everybody, though, so personal data is hidden from fellow members, too.
- **It is not a business.** No advertising, no fees, no sale of data. No money goes through the service.
- **There is no public storefront.** Only members see listings.
- **Members are adults:** the service is for people aged 18 or over.

We do not conclude from this that the GDPR does not apply. The exemption for personal and household activities is meant for people minding their own affairs, not for somebody who runs a server for others.

## 2. What, why and on which basis

| Data | Purpose | Basis (Art. 6(1) GDPR) | Kept |
|---|---|---|---|
| Telegram id, username and name | signing in, notifications, contact after a reservation | contract (b) | while the account exists |
| Listings, photos, prices and their history | the sale itself; the history exposes false discounts | contract (b) | until the owner deletes them |
| Chats | agreeing without revealing contacts | contract (b) | a year after the listing was closed |
| Deals and hand-over codes | recording the agreement, confirming the hand-over | contract (b); after an account is deleted, the other side's legitimate interest (f) | while the server runs, without the name once the account is deleted |
| Profile photo | recognising a person | consent (a) | until switched off |
| Reviews, trust card, “Experienced member” mark | knowing whom one deals with, without a name | legitimate interest (f) | while the account exists; reviews about others stay without the name |
| Who invited whom | vouching instead of checking documents | legitimate interest (f) | while the account exists |
| Reports, warnings, journal, bans | settling disputes and stopping fraud | legitimate interest (f) | while the account exists; the journal, without names, while the server runs |
| Photo fingerprint, camera model, time taken | finding other people's photos in listings | legitimate interest (f) | as long as the photo |
| Fingerprint of the id of banned and suspended people | so that deleting the account does not evade a ban | legitimate interest (f) | a year |
| Member list on a backup server | so that the community does not vanish with the server | legitimate interest (f) | while connected, and after that until its administrator deletes the copy |
| Encrypted copies on a backup server | recovering data | legitimate interest (f) | the same |
| Readable copies on a backup server | going on there at once | consent (a) | until withdrawn; the server may have kept what it already received |

The service asks for no special categories of data (health, religion, opinions). The app does not collect phone numbers, e-mail addresses, documents, card details, location or IP addresses.

## 3. Why a legitimate interest is enough

Three questions for each: is it needed, would less do, does it harm anybody.

**Trust card and reviews.** A neighbour one does not know needs to be judged somehow before a deal. Showing the name and the Telegram profile would be simpler, but would reveal more. So only numbers are visible before a reservation. People expect this where things are bought and sold.

**The “Experienced member” mark.** The same purpose, at a glance. It is an automatic assessment, therefore:
- it gives no advantages and does not affect the order of listings or any limits;
- there is no bad mark, and having none means nothing;
- the policy says what counts; the exact weights are not disclosed, so that nobody can game it;
- it can be switched off in the settings. Whoever does so does not see the marks of others either, but still sees the trust cards, so objecting costs them little;
- the administrator sees the calculation and must explain it when asked.

It decides nothing for people, so we do not consider it a decision under Art. 22 GDPR. If it ever brings privileges, this must be reconsidered.

**Invitations.** Vouching replaces checking documents: we collect less that way. The downside: an invitee's violations show on the card of whoever invited them. They are shown as a number, without names.

**Moderation, warnings, bans.** Without them one fraudster spoils it for all. People decide, not the program. The person gets the reason if one was given (it is mandatory for warnings and bans) and can object. The journal has no names, unless a moderator writes them.

**Photo check.** Photos are compared only with photos of other listings. Faces are not recognised, coordinates are removed.

**Fingerprint of banned people.** Without it a fraudster deletes the account and comes back. Not the id is kept but a keyed fingerprint, and only for a year. The key is in the same database, so it does not protect from the administrator.

**Delayed deletion.** An unresolved report puts a deletion off for 30 days at most, and a banned person asks the administrator for it. Otherwise the traces of a fraud could be erased at once. The person is warned, and a refusal must be explained.

**Backup server.** Without one, a failure destroys everything. It always gets the member list with Telegram ids: it could not recognise people otherwise. This is the most sensitive point, so everybody is told, new members before they join, and everything else is stored encrypted unless they consent.

## 4. What can go wrong

| Risk | What is done | What remains |
|---|---|---|
| A member collects others' data | names are hidden, views are limited, moderators are alerted | screenshots |
| A fraudster poses as a neighbour | invitations, warnings in chats, the hand-over code, reports | two accomplices |
| The administrator reads too much | the policy says plainly that they can | there is no end-to-end encryption: it is a matter of trust |
| The database leaks | sign-in keys are stored as fingerprints | chats and ids are readable: encrypt the disk and the backups |
| A moderator is wrong | the reason, the journal, objecting and undoing | people answer for what people decide |
| The administrator of a backup server | terms when connecting, encryption | sees who is in the community |

**Is a full impact assessment (DPIA, Art. 35) needed?** In our view, no: there are few people, no special categories of data, and the program takes no decisions with serious consequences. Reconsider if members run into thousands, if children join, or if the mark starts to bring anything.

## 5. Who else receives data

- **Telegram:** sign-in and notifications, including the beginning of a message and the contact after a reservation. It has its own rules and may keep data outside the EU.
- **Hosting:** everything on the server. *A data processing agreement is needed.*
- **Backup server:** *which, whose, what was agreed.*
- **Exchange rate service:** nothing about people.

## 6. When somebody writes to you

You must answer within a month.

| Request | What to do |
|---|---|
| What do you know about me? | “Download my data” in the settings; answer about the mark and reports yourself |
| Delete me | “Delete my account”; a banned person's request appears in your settings |
| Correct it | members change their name and listings themselves |
| No mark for me, please | the switch in the settings |
| I disagree with a ban or a warning | look into it, answer, undo it if it was wrong |

## 7. If data leaks

1. Stop it: take the server offline, change the bot token and passwords.
2. Write down what happened, when, and who is affected.
3. Tell the supervisory authority within **72 hours**. This is unnecessary only if harm to people is unlikely; then write down why you think so.
4. If the harm may be serious, warn the members at once.

## 8. Check on your side

- [ ] `admin-name` and `admin-contact` are set
- [ ] the disk and the database backups are encrypted
- [ ] only those who need it have access to the server and the database
- [ ] there is an agreement with the hosting company
- [ ] there is an agreement with the administrator of the backup server
- [ ] the retention periods in the settings suit you
- [ ] the logs of the hosting and the proxy do not keep IP addresses longer than needed
- [ ] there are no third-party analytics, or members are told about them

## Conclusion

The service collects little, and only so that acquaintances can give away, sell or swap things in peace. Names and contacts are hidden before a reservation, people take the decisions, and anybody can object to the administrator. *I consider that the legitimate interest does not override the members' rights. Name, date.*
