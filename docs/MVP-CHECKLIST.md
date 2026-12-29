# MVP walkthrough

Every scenario of [DESIGN §3](DESIGN.md#3-core-scenarios) by hand, in the browser. It takes about
20 minutes. The same path runs automatically as `TestMVPWalkthrough`
(`internal/command/mvp_integration_test.go`, part of `make test-int`); change both together.

## Before you start

```sh
make db && make dev-seed && make run     # then open http://localhost:8080
```

- Sign in on the start page by picking a dev user. To switch: avatar menu → **Sign out** → pick
  another. Two browser profiles (or a private window) save a lot of switching.
- Notifications the bot would send: avatar menu → **Dev notifications** (any user).
- To start over: `make db-down`, `docker volume rm gorage_pgdata`, `rm -r var/blobs`, then the
  commands above. This deletes all local data.

| User | Who |
|---|---|
| Anna Admin | Instance admin, owner of Maple House 12 |
| Boris | Moderator of Maple House 12, invited by Anna |
| Clara | Member of Maple House 12 and Old Friends; interface in English, prices in euros |
| Dmitry | Member of Maple House 12, invited by Clara; prices in roubles |
| Emma | Owner of Old Friends |
| Fyodor | Waits for approval in Old Friends; no currency chosen yet |

## 1. Join

- [ ] **Boris** → Communities → Maple House 12 → Invites → create a link, copy it.
- [ ] **Fyodor**: the first sign-in asks for a currency. Open the link: the community, who invites,
      **Join** → a member at once.
- [ ] Fyodor's Old Friends membership still waits: its listings are not visible.
- [ ] **Emma** → Old Friends → Members → approve Fyodor. Fyodor gets a notification and sees the
      listings.

## 2. List an item

- [ ] **Clara** → **Post a listing**: "Sofa bed", furniture, negotiable, 100 EUR, one or more
      photos, visible in Maple House 12 only.
- [ ] **Dmitry** sees it in the feed; **Emma** does not, and its address shows "Listing not found".
- [ ] **Clara** edits the visibility to everyone on this instance: Emma sees it. Change it back.

## 3. Browse

- [ ] **Dmitry** searches for "стул" and finds "Стулья деревянные, 4 шт".
- [ ] Filters: a category, "Free", a community. The address keeps them; Back restores them.
- [ ] "Sofa bed" shows about "≈ 8 800 ₽" under the price in euros, and the rates source is linked at
      the bottom. A price range of 8500–9000 finds it.
- [ ] Settings → Currency → euros: the estimates now stand next to rouble prices.
- [ ] The heart adds the sofa to Favourites.

## 4. Negotiate

- [ ] **Dmitry** opens the sofa and offers 80 with the text "Write me on Telegram, +7 900 123-45-67".
- [ ] **Clara**: an unread badge, a notification without Dmitry's name, and a safety warning next to
      the message. She answers with a counter-offer of 90.
- [ ] **Dmitry** accepts it: both chats say the price is agreed, and Clara is notified.
- [ ] With both chats open, new messages appear without a reload.
- [ ] **Fyodor** opens "Монитор Dell 27"": the seller has no name, only a trust card.

## 5. Reserve

- [ ] **Clara** in the chat reserves the sofa for Dmitry; 90 is already filled in. Both see each other's name and
      contact on the deal page and in the notifications.
- [ ] **Boris** sees "Reserved" and joins the waitlist.
- [ ] Clara cannot edit the reserved listing.

## 6. Complete

- [ ] **Dmitry** cancels: the contact disappears, the listing is active again, Boris is notified.
- [ ] **Clara** reserves it for Dmitry again and confirms the hand-over. Dmitry is asked to confirm
      and sees the date on which the deal completes by itself.
- [ ] **Dmitry** confirms: the deal is completed, the listing leaves the feed, both are asked for a
      review.
- [ ] Dmitry leaves 👍 with a text; it appears in Clara's profile without his name for people who are
      not entitled to see it.

## 7. Moderate

- [ ] **Clara** reports "Монитор Dell 27"".
- [ ] **Boris** → Maple House 12 → Reports → hide the listing with a reason. Dmitry is notified; the
      others no longer find it.
- [ ] **Anna** → Members → suspend Clara together with those she invited: Dmitry loses access too,
      Fyodor (invited by Boris) does not.
- [ ] **Fyodor** → Journal: two entries with reasons and numbers but no names, and the chain is
      reported intact.

## 8. Interface

- [ ] Settings → Language switches everything, including new notifications.
- [ ] Light and dark theme; a phone-sized window (bottom navigation, the round "+" button).

## 9. With a real bot (optional)

Needs a bot and, for the last two points, an HTTPS address; see [README, "Telegram"](../README.md#telegram).

- [ ] `/start` answers in the user's language; notifications arrive in Telegram.
- [ ] Sign-in with the Login Widget.
- [ ] The Mini App signs in by itself, opens invites (`?startapp=inv_…`) and follows the theme.
