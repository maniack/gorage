# gorage — federation

Status: agreed design, implemented; switching and recovery tried with real bots on two servers. Change only with the owner's agreement. Steps F1–F6 are in [PLAN.md](PLAN.md).

## 1. The idea

**A community outlives its server.** If a server disappears, members continue on another one with their listings, deal history, chats and place in the community.

- A community has one **main** server, where everybody works, and one or more **backup** servers that receive copies automatically.
- If the main server dies, the owner presses a button on a backup, and that becomes the main one.
- Servers know each other's addresses and tell each other when one moves, so people can always find their community.

Example used below: *Maple House* lives on Alice's server and is backed up to Bob's. *Book Club*, also on Alice's server, is backed up to Carol's. Dave is a member of both.

**Not goals:** showing listings to other communities, public content, several main servers at once, end-to-end encrypted chats. A server without backups works exactly as today.

## 2. Who does what

| Person | Needs to know |
|---|---|
| Member | There is a main and a backup server; an "Allow" button |
| Community owner | Exchange codes with the backup's admin; keep the rescue file; press the button if the main server dies |
| Server admin | Agree to a backup by exchanging codes |
| **Rescuer** | Someone the owner appoints in advance; can do the owner's part in an emergency |

At least one rescuer is strongly recommended: without one, a community whose owner disappears with the server cannot be switched.

**A new owner.** The owner can hand the role over (DESIGN §2). The previous owner stays a rescuer, so copying goes on with their key; the new owner makes their own and may then dismiss them. Backups get a fresh copy at once.

## 3. Connecting a backup server

1. The owner asks for a backup; the main server's admin allows it.
2. The owner gets a one-time code (valid for 1 hour) and passes it personally to the other server's admin.
3. That admin enters it, sees what they are agreeing to, and gets a reply code to pass back.
4. The owner enters the reply code. The servers are connected.

The codes carry the fingerprints of the servers' keys and a random secret, so each side knows it reached the right server. Either side can disconnect at any time.

## 4. What the backup receives

| Data | Backup can read it |
|---|---|
| Community settings, moderation journal | Yes |
| **Member list:** Telegram id, role, status, who invited whom | Yes. Without it the backup could not recognise anyone |
| Profile, listings, photos, deals, reviews of members who pressed **Allow** | Yes |
| A chat, if **both** people pressed Allow | Yes |
| Everything else | No: a **locked copy** |

**Silence is not consent.** Members are told who runs the backup and what it would read, and are reminded for a week; they can allow later or withdraw. People who join later are told before they join and asked then. Members who are pending or suspended are in the member list too, so they are told once. Somebody who has not allowed appears in other people's deals and reviews as "Member", under an id the backup cannot connect with them; when they recover their data, they take their place again.

**The answer is recorded on the main server only**, which already holds the data. A backup cannot claim that somebody agreed.

**Locked copies** are files encrypted to the **rescue keys**, one per person and one per chat, so that one can be opened without the others. The backup never has these keys.

**Rescue key:** one each for the owner and the rescuers, created and used by the `gorage` program on their own computer, never on a server's web page. Members see who holds one, since it opens all locked copies.

Copies are renewed periodically: every five minutes if somebody has allowed the backup, otherwise hourly by default. Only what changed is sent.

**Limits, stated in the UI:** the admins of the main server, and of a backup a member allowed, can technically read that member's data, chats included. Disconnecting a backup, or withdrawing consent, stops new data but cannot make it forget what it has.

## 5. When the main server dies

1. Until somebody acts, the backup is **read-only**: people who allowed it see their community, deals and contacts.
2. The owner or a rescuer opens the backup in Telegram, is recognised by the member list, and presses "Make this server the main one".
3. Those who pressed Allow continue at once. Everybody else is still a member, with their data locked.
4. They tap "Recover my data". The owner or a rescuer gets a one-hour code on the backup and runs `gorage rescue open` on their computer: it downloads the requested copies, asks about each person, opens them with the rescue key and sends back only those. The key never leaves the computer. That person agrees to the server by asking. A chat opens once both have.

**Proof.** Both the switch and a recovery request carry Telegram's own signature of the launch data, which others can verify without the bot's token. It is tied to the action and must be fresh. The backup's admin therefore cannot forge the owner's switch or a member's request. It exists only in the Mini App, so these two actions are done from Telegram, not from a browser.

**If the main server is alive, the lead passes only by mutual consent.** Telegram signs the opening of a link, not the press of a button, so a backup's admin could trick the owner into opening a prepared one. A main server that was running at the moment of the switch therefore does not give way by itself: it stays the main one and asks the owner, on its own pages, whether they did it. If it was running but cut off from the network, the owner confirms once it is reachable again.

**The old server returns.** If it was down at the moment of the switch, for at least an hour, it checks the signature, becomes read-only and points to the new main server. Changes that had not been copied are shown to their authors to repeat; nothing is merged silently. Every switch has a number, the highest valid one wins, and the owner outranks a rescuer.

**A backup that has not heard of a new owner.** If the main server dies between a change of owner and the next copy, the backup still takes the previous owner for the owner. A main server that comes back does not give way to a switch they made there, however long it was down: it asks the new owner. After a move to such a backup the previous owner is the owner there, and the new one is told to have the role handed over again.

**A planned move** is the same button, confirmed on the working main server, with nothing lost.

## 6. Servers know each other

**The case it is for.** Alice's server dies. Bob has meanwhile moved to a new address, which Dave does not know. Dave opens Carol's server, known from Book Club, and finds there where Bob is now.

- Every server has a permanent key and a signed **card**: name, address, version number. The address can change, the key cannot. A higher version number replaces a lower one, so nobody else can change it.
- **Acquaintance.** Connected servers know each other. A server also **introduces** its acquaintances: Alice's server introduces Carol's and Bob's while all is well, so Bob can later tell Carol directly.
- **Moving.** A server at a new address sends its card to everyone it knows. Servers also exchange cards about once an hour, which covers those that were offline.
- **For people:** a "Known servers" page, for signed-in members, with names, current and former addresses. Dave finds Bob's, signs in with Telegram, and sees Maple House there. The backup's name and address are also shown in the community in advance.
- **Privacy.** Cards say nothing about communities or people. Carol's server does not learn that Dave is in Maple House, or that it exists.
- **Consent.** Nothing is passed on until the admin agrees; the settings ask about it. The agreement is part of the signed card, so every server can check it, and it can be withdrawn. The UI says what is lost then.
- **Acquaintance is not trust.** It gives no access to any data; that needs the codes of §3.
- Protection: a card is accepted after the server at that address proves its key; limits per source; a blocklist; no requests to private, loopback or link-local addresses; servers silent for 90 days are dropped.

It does not help if nobody had a backup, or if everyone who knew the new address is gone.

## 7. Technical notes

- People from other communities appear in a copy only as a nameless side of a deal; chats with them are not copied. Invite links are not copied either.
- Global ids next to the local ones for everything that is copied. The journal hash covers the numeric community id, so the original one is kept for verification.
- An instance ban travels as a suspension in the community; otherwise the person would be active again on the backup.
- Listings for the whole instance are copied with every community the seller is in. After a switch, a listing of two communities on different servers becomes two; the seller is warned.
- Deletions reach backups after a grace period, so a mistake or a compromised server cannot wipe the copy at once.
- The ordinary tables stay what the application reads; visibility stays in SQL.
- Stays local: sessions, favourites, exchange rates, instance admins.
- Each server has its own bot, and a bot cannot write first: "Allow" also opens the backup's bot so that the member can press Start.
- Candidates: `filippo.io/age` (BSD-3-Clause) for locked copies, stdlib Ed25519 for signatures.
- The server key belongs in the server's own backup.

## 8. What this does not protect from

- Changes made after the last copy are lost.
- An admin can read what they are allowed to and tamper with their own server.
- After a switch during a mere connection loss, both servers may briefly accept changes; people sort out a double sale.
- A backup's admin can trick a member into opening a link that asks for their data to be recovered. The program therefore reminds the owner or rescuer to ask that person first; the decision is theirs.
- Telegram remains necessary for sign-in and notifications.

## 9. Decisions

| Topic | Decision |
|---|---|
| Switching | A person presses the button; until then the backup is read-only |
| Member list | A backup sees it without asking each member; members are told |
| Switching while the main server is alive | Only by mutual consent: the owner also confirms on the main server |
| Replacing an owner who has disappeared | Not possible for now; a rescuer can still switch servers |
| Several main servers at once | No: conflicts and forged consent cost more than a short pause |
