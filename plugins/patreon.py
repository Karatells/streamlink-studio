"""
$description Patreon native livestreams (GetStream Video)
$url patreon.com
$type live
$account Required (a Patreon account that has access to the event)
"""

import logging
import re
from urllib.parse import quote

from streamlink.plugin import Plugin, PluginError, pluginargument, pluginmatcher
from streamlink.stream.hls import HLSStream


log = logging.getLogger(__name__)

# Public application key of Patreon's web client
STREAM_API_KEY = "ezwwjrd7jqah"
STREAM_API = "https://video.stream-io-api.com/api/v2/video/call"


def find_key(data, *names):
    """Return the first non-empty string stored under one of the names, at any depth"""
    if isinstance(data, dict):
        for name in names:
            if isinstance(data.get(name), str) and data[name]:
                return data[name]
        data = list(data.values())
    if isinstance(data, list):
        for item in data:
            found = find_key(item, *names)
            if found:
                return found
    return None


@pluginmatcher(re.compile(
    r"https?://(?:www\.)?patreon\.com/(?:[^/?#]+/events/|posts/(?:[^/?#]*-)?)(?P<post_id>\d+)/?(?:[?#]|$)",
))
@pluginmatcher(re.compile(
    r"https?://(?:www\.)?patreon\.com/(?:(?:c|cw)/)?(?!(?:posts|api|home|login|c|cw)(?:[/?#]|$))"
    r"(?P<vanity>[\w-]+)(?:/(?:home|posts|about))?/?(?:[?#]|$)",
))
@pluginargument(
    "session-id",
    sensitive=True,
    metavar="VALUE",
    help="Value of the session_id cookie from a browser where you are logged in to Patreon.",
)
class Patreon(Plugin):
    def _json(self, method, url, **kwargs):
        res = self.session.http.request(method, url, raise_for_status=False, **kwargs)
        if res.status_code >= 400:
            # the URL is left out on purpose, so that no secrets end up in logs
            raise PluginError(f"HTTP {res.status_code} from {url.split('?')[0]}")
        try:
            return res.json()
        except ValueError:
            raise PluginError(f"Invalid JSON from {url.split('?')[0]}") from None

    def _get_post(self, post_id):
        data = self._json(
            "GET",
            f"https://www.patreon.com/api/posts/{post_id}",
            params={"include": "livestream.display,livestream.state"},
        )
        post = data.get("data", {}).get("attributes", {})
        media = next((i for i in data.get("included", []) if i.get("type") == "media"), {})
        return post, media.get("attributes", {}), data

    def _find_events(self, vanity):
        """IDs of the creator's events which are listed on their page (the "Happening now" section)"""
        page = self.session.http.get(f"https://www.patreon.com/cw/{vanity}").text
        return list(dict.fromkeys(re.findall(rf"/{re.escape(vanity)}/events/(\d+)", page, re.IGNORECASE)))

    def _find_post(self):
        """The post given by the URL, or the creator's post which is live right now"""
        groups = self.match.groupdict()
        post_ids = [groups["post_id"]] if groups.get("post_id") else self._find_events(groups["vanity"])
        for post_id in post_ids:
            post, media, data = self._get_post(post_id)
            if post.get("post_type") == "livestream_native" and media.get("state") == "live":
                return post_id, post, data

        log.info("No live stream right now")
        return None

    def _get_stream_token(self):
        page = self.session.http.get(self.url).text
        csrf = re.search(r'<meta name="csrf-token" content="([^"]+)"', page)
        if not csrf:
            raise PluginError("CSRF token not found on the page")

        data = self._json(
            "POST",
            "https://www.patreon.com/api/stream-chat/user-token",
            headers={
                "Accept": "application/vnd.api+json",
                "Content-Type": "application/vnd.api+json",
                "Origin": "https://www.patreon.com",
                "Referer": self.url,
                "X-CSRF-Signature": csrf[1],
            },
            data="{}",
        )
        token = find_key(data, "token")
        if not token:
            raise PluginError("No Stream token in the response, check the session_id value")
        return token

    def _get_streams(self):
        session_id = self.get_option("session-id")
        if session_id:
            # bound to patreon.com, so it is never sent to Stream or the video CDN
            self.session.http.cookies.set("session_id", session_id, domain=".patreon.com", path="/")

        found = self._find_post()
        if not found:
            return None
        post_id, post, data = found
        self.id = post_id
        self.title = post.get("title")

        if not post.get("current_user_can_view"):
            # raised, not logged: "streamlink --json" hides log messages, and this must not look like "offline"
            raise PluginError("No access. Pass --patreon-session-id of an account that is a member of this creator, "
                              "on a tier which includes this stream.")

        cid = find_key(data, "livestream_id", "livestreamId")
        if not cid:
            raise PluginError("Stream call ID not found in the post data")
        call_type, _, call_id = cid.rpartition(":")

        call = self._json(
            "GET",
            f"{STREAM_API}/{quote(call_type or 'livestream', safe='')}/{quote(call_id, safe='')}",
            params={"api_key": STREAM_API_KEY},
            headers={
                "Authorization": self._get_stream_token(),
                "stream-auth-type": "jwt",
            },
        )
        hls_url = find_key(call.get("call", {}).get("egress", {}).get("hls", {}), "playlist_url")
        if not hls_url:
            raise PluginError("Stream has no HLS playlist for this call (it may be delivered over WebRTC only)")

        streams = HLSStream.parse_variant_playlist(self.session, hls_url)
        return streams or {"live": HLSStream(self.session, hls_url)}


__plugin__ = Patreon
