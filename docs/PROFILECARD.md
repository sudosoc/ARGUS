# Public profile cards

`profilecard` reads the public profile page of the username you typed on each big network, **the way a visitor who is not signed in sees it**,
and turns it into a person record for identity resolution. It is built into ARGUS: no program to install, and it runs in the
*Identify*, *Check a claimed identity* and *See what is exposed* questions.

## What it reads

| Place | What a visitor's page can give |
|---|---|
| Instagram | name, bio, picture, followers, following, posts (from the page's own description) |
| Facebook | name, description, picture (most profiles show a sign-in page) |
| Threads | name, bio, followers, threads |
| TikTok | name, bio, picture, followers, following, likes, videos, verified, region, the link in the bio |
| YouTube | channel name, description, picture, subscribers, videos |
| Twitch, Snapchat, Pinterest, SoundCloud, Medium | name, description, picture |
| Telegram | name, description, picture, subscribers or members, links in the description |
| Steam | real name (if public), location, member since, summary, picture |
| Linktree, Carrd, bio.link, Beacons, about.me, lnk.bio, Solo.to, Taplink, Campsite | name, text and **every link the person lists** |
| Tumblr, Substack, Bandcamp, Gumroad, Behance, Dribbble, Vimeo, DeviantArt, Flickr, Spotify, Last.fm, Letterboxd, Hashnode, Product Hunt, Patreon, Ko-fi, VK, Kick | name, description, picture (what the page's own tags give) |

Beyond the card it also reads every address the page **declares as the owner's** (`rel="me"`, the links of a link-in-bio page).

## Every account the username scan found

The username scan (`social`) says *an account with this name exists on site X* for thousands of sites. When `profilecard` is part of the run, ARGUS then
reads the public page of up to 60 of those accounts (one page each, skipping the ones already read) and keeps a real profile: a name, a bio, a picture,
the links on the page. A sign-in page, a challenge, an error page that answers 200, or a landing page that never mentions the handle is dropped quietly, so
this adds data without adding noise.

## Dates

When the page states when the account was made (TikTok, Steam, YouTube) it goes onto the timeline as *account created*.

## Following the link in the bio

Up to two personal sites a profile links to are read (one page each). What such a site says is **attributed to the profile only when the site
links back to it** (verified both ways, the way `rel="me"` works): then its other accounts and e-mail addresses are added to the record, the
finding is marked *verified by their own site* and its confidence goes up. A site that does not link back is shown as a lead only, with a note,
because a bio can link to anyone's site. A verified site's domain and the handles of its accounts also become leads ARGUS follows (the domain, profile and username collectors you selected). Every address is checked to be a public host before it is asked for, and redirects are followed by hand
with the same check, so a bio cannot make ARGUS read an internal address.

## In Compare

If one candidate's profile links to the other's account, **Compare** says so (“Linked from the other profile”, or “Linked both ways”): the
owner's own statement is stronger evidence than a similar picture or a similar name, and it outweighs a different name (an alias, a stage name).

## What it does not do

* It never signs in, uses a cookie, a token or a private interface.
* Most large networks answer a visitor with a **sign-in page** for part or all of this. Then nothing is read, the account is **not** reported as
  missing (it may exist), and the gap is listed in the coverage so you can open it by hand. Expect little from Facebook, and often from Instagram;
  Telegram, TikTok, Steam, Linktree and the smaller sites give the most.
* X (Twitter) needs JavaScript or an account, so it is not read; the manual links cover it.
* One page per place per username you typed: never a guessed username.

The page formats of these sites change often; the readers are tested on saved pages, not on the live sites, so a change on a site can make one reader return
nothing until it is updated. Use `argus -doctor` and the *Source status* view (it now probes Instagram, Facebook, TikTok, Telegram, Steam, YouTube, Threads, Linktree, Tumblr and Reddit) to see what your network can reach.
