"""translate github event metadata into a single kallisti chat message."""

import http.client
import json
import os
import re
import time
from pathlib import Path
from urllib.parse import urlsplit


def label(value):
    # keep user data on one line without active links, mentions or markup.
    clean = re.sub(r"(?<![0-9])\.|\.(?![0-9])", " ", value)
    return " ".join(re.sub(r"[^\w .,/!?+()'-]", " ", clean).split())[:140]


def message(repo, event, data, merged_pr=""):
    base = f"https://github.com/{repo}"
    if event == "workflow_dispatch":
        return f"{repo} · Kallisti notification test\n{base}"
    actor = data.get("sender", {}).get("login", "GitHub")
    if event == "issues" or event == "issue_comment":
        item = data["issue"]
        kind = "PR" if "pull_request" in item else "issue"
        verb = "commented on" if event == "issue_comment" else data["action"]
        number = int(item["number"])
        path = "pull" if kind == "PR" else "issues"
        url = f"{base}/{path}/{number}"
        if event == "issue_comment":
            url += f"#issuecomment-{int(data['comment']['id'])}"
        summary = f"{actor} {verb} {kind} #{number} · {label(item['title'])}"
    elif event.startswith("pull_request"):
        item = data.get("pull_request")
        # the main push handles merges, including merges from forks.
        if not item or (event == "pull_request" and item.get("merged")):
            return None
        number = int(item["number"])
        url = f"{base}/pull/{number}"
        if event == "pull_request_review_comment":
            verb = "commented on"
            url += f"#discussion_r{int(data['comment']['id'])}"
        elif event == "pull_request_review":
            review = data["review"]
            verb = {
                "approved": "approved",
                "changes_requested": "requested changes on",
            }.get(review["state"], "reviewed")
            url += f"#pullrequestreview-{int(review['id'])}"
        elif data["action"] == "ready_for_review":
            verb = "requested review of"
        else:
            verb = data["action"]
        summary = f"{actor} {verb} PR #{number} · {label(item['title'])}"
    elif event == "push":
        if data.get("deleted"):
            return None
        sha = data["after"]
        if re.fullmatch(r"[1-9][0-9]*", merged_pr):
            url = f"{base}/pull/{merged_pr}"
            summary = f"{actor} merged PR #{merged_pr} into main · {sha[:7]}"
        else:
            url = f"{base}/commit/{sha}"
            summary = f"{actor} pushed to main · {sha[:7]}"
    elif event == "create":
        summary = f"{actor} created {data['ref_type']} {label(data['ref'])}"
        url = base + ("/tags" if data["ref_type"] == "tag" else "/branches")
    elif event == "fork":
        summary = f"{actor} forked the repository"
        url = f"{base}/forks"
    elif event == "release":
        summary = f"{actor} published {label(data['release']['tag_name'])}"
        url = f"{base}/releases"
    elif event == "workflow_run":
        run = data["workflow_run"]
        if run["conclusion"] != "failure":
            return None
        summary = f"{label(run['name'])} failed · {run['head_sha'][:7]}"
        url = f"{base}/actions/runs/{int(run['id'])}"
    else:
        return None
    return f"{repo} · {summary}\n{url}"


def deliver(endpoint, content):
    url = urlsplit(endpoint)
    if (
        url.scheme != "https"
        or not url.hostname
        or url.username is not None
        or url.query
        or url.fragment
        or not re.fullmatch(r"/api/webhooks/[0-9]+/[A-Za-z0-9_-]+", url.path)
    ):
        raise SystemExit("Expected an HTTPS Kallisti webhook URL")
    payload = json.dumps({"content": content})
    for attempt in range(3):
        conn = http.client.HTTPSConnection(url.hostname, url.port, timeout=12)
        try:
            conn.request(
                "POST", url.path, payload, {"Content-Type": "application/json"}
            )
            status = conn.getresponse().status
        finally:
            conn.close()
        if status in (200, 204):
            return
        # only retry explicit rate limits. a timeout could mean the post arrived.
        if status != 429 or attempt == 2:
            raise SystemExit(f"Kallisti delivery refused (HTTP {status})")
        time.sleep(2 ** (attempt + 1))


def main():
    endpoint = os.getenv("KALLISTI_WEBHOOK_URL")
    event = os.environ["GITHUB_EVENT_NAME"]
    if not endpoint:
        if event == "workflow_dispatch":
            raise SystemExit("Set the KALLISTI_WEBHOOK_URL Actions secret first")
        print("Notifications disabled: webhook secret unavailable")
        return
    data = json.loads(Path(os.environ["GITHUB_EVENT_PATH"]).read_bytes())
    content = message(
        os.environ["GITHUB_REPOSITORY"], event, data, os.getenv("MERGED_PR", "")
    )
    if content:
        try:
            deliver(endpoint, content)
        except (OSError, ValueError, http.client.HTTPException) as exc:
            # never print the exception, request path or response body.
            raise SystemExit(
                f"Kallisti delivery failed ({type(exc).__name__})"
            ) from None
        print("Kallisti accepted the notification")


if __name__ == "__main__":
    main()
