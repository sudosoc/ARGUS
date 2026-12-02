# Copyright (C) 2026 Seif, SUDOSOC
# SPDX-License-Identifier: AGPL-3.0-only
#
# Reads the PUBLIC part of an Instagram account with Instaloader, never signed in, and prints one JSON object.
# It is run by ARGUS with the Python that has Instaloader installed:  python instagram.py <username> <max posts>
#
# What it does not do: it never logs in, never loads a session or a cookie, never reads stories, highlights, followers,
# private accounts or anything that needs an account, and it gives up at the first refusal instead of waiting it out.
import itertools
import json
import sys

out = {"user": sys.argv[1] if len(sys.argv) > 1 else "", "posts": []}


def done(**kw):
    out.update(kw)
    print(json.dumps(out, ensure_ascii=False))
    sys.exit(0)


try:
    import instaloader
    from instaloader import exceptions as ex
except Exception as e:  # not installed in this Python
    done(error="not_installed", detail=str(e))

user = out["user"]
limit = max(0, min(int(sys.argv[2]) if len(sys.argv) > 2 else 24, 200))
L = instaloader.Instaloader(
    quiet=True, sleep=False, download_pictures=False, download_videos=False, download_video_thumbnails=False,
    download_geotags=False, download_comments=False, save_metadata=False, compress_json=False,
    max_connection_attempts=1, request_timeout=20.0, iphone_support=False,
)


def refused(e):
    msg = str(e)
    low = msg.lower()
    if "connectionpool" in low or "tunnel connection" in low or "name or service" in low or "timed out" in low or "proxyerror" in low:
        return "connection"  # the network, not Instagram, said no
    if isinstance(e, ex.TooManyRequestsException) or "429" in msg or "Please wait" in msg:
        return "rate_limited"
    if isinstance(e, (ex.LoginRequiredException, ex.QueryReturnedForbiddenException)) or "login" in msg.lower() or "401" in msg or "403" in msg:
        return "login_required"
    return "connection"


try:
    p = instaloader.Profile.from_username(L.context, user)
except ex.ProfileNotExistsException:
    done(error="not_found")
except ex.InstaloaderException as e:
    done(error=refused(e), detail=str(e)[:300])
except Exception as e:
    done(error="connection", detail=str(e)[:300])

prof = {}
for k in ("userid", "username", "full_name", "biography", "followers", "followees", "mediacount", "igtvcount", "is_private", "is_verified",
          "external_url", "business_category_name", "is_business_account", "profile_pic_url", "has_public_story", "biography_hashtags", "biography_mentions"):
    try:
        prof[k] = getattr(p, k)
    except Exception:
        pass
out["profile"] = prof
if prof.get("is_private"):
    done(private=True)

try:
    for post in itertools.islice(p.get_posts(), limit):
        item = {"shortcode": post.shortcode, "date": post.date_utc.strftime("%Y-%m-%dT%H:%M:%SZ"), "caption": post.caption or "",
                "hashtags": list(post.caption_hashtags), "mentions": list(post.caption_mentions), "likes": post.likes, "comments": post.comments,
                "url": post.url, "is_video": post.is_video, "typename": post.typename, "mediacount": post.mediacount}
        for k in ("accessibility_caption", "title"):
            try:
                v = getattr(post, k)
                if v:
                    item[k] = v
            except Exception:
                pass
        try:
            if post.is_video:
                item["video_url"] = post.video_url
                item["video_views"] = post.video_view_count
                item["video_seconds"] = post.video_duration
            loc = post.location
            if loc:
                item["location"] = {"name": loc.name, "lat": loc.lat, "lng": loc.lng}
            tagged = list(post.tagged_users)
            if tagged:
                item["tagged"] = tagged
            if post.is_sponsored:
                item["sponsored"] = True
            if post.is_pinned:
                item["pinned"] = True
        except Exception:
            pass
        try:  # the other pictures of a multi-picture post are already in the data Instagram sent: no extra request
            kids = ((getattr(post, "_node", None) or {}).get("edge_sidecar_to_children") or {}).get("edges", [])
            more = [k.get("node", {}).get("display_url") for k in kids]
            item["more_media"] = [m for m in more if m][:9]
        except Exception:
            pass
        out["posts"].append(item)
except ex.InstaloaderException as e:
    out["partial"] = refused(e)
    out["detail"] = str(e)[:300]
except Exception as e:
    out["partial"] = "connection"
    out["detail"] = str(e)[:300]
done()
