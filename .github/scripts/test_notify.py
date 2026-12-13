import json
import unittest
from unittest.mock import Mock, patch

import notify

REPO = "example/project"
URL = "https://chat.example.org/api/webhooks/42/test-only"
ITEM = {
    "number": 7,
    "title": "fix @everyone\nhttps://example.org/\u202e",
    "body": "private text",
}
EVENT = {
    "sender": {"login": "alex"},
    "issue": ITEM,
    "pull_request": ITEM,
    "action": "opened",
    "comment": {"id": 42, "body": "private text"},
}


class Notifications(unittest.TestCase):
    def test_events(self):
        cases = [
            ("issues", {}, "opened issue #7", "/issues/7"),
            ("issue_comment", {}, "commented on issue", "/issues/7#issuecomment-42"),
            (
                "issue_comment",
                {"issue": dict(ITEM, pull_request={})},
                "commented on PR",
                "/pull/7#issuecomment-42",
            ),
            ("pull_request", {}, "opened PR #7", "/pull/7"),
            ("pull_request", {"action": "closed"}, "closed PR #7", "/pull/7"),
            ("pull_request", {"action": "reopened"}, "reopened PR #7", "/pull/7"),
            (
                "pull_request",
                {"action": "ready_for_review"},
                "requested review of PR #7",
                "/pull/7",
            ),
            (
                "pull_request_review",
                {"review": {"state": "changes_requested", "id": 8}},
                "requested changes",
                "/pull/7#pullrequestreview-8",
            ),
            (
                "pull_request_review_comment",
                {},
                "commented on PR",
                "/pull/7#discussion_r42",
            ),
            ("push", {"after": "abc12345"}, "pushed to main", "/commit/abc12345"),
            ("fork", {}, "forked", "/forks"),
            (
                "create",
                {"ref_type": "branch", "ref": "fix/media"},
                "created branch fix/media",
                "/branches",
            ),
            (
                "release",
                {"release": {"tag_name": "v0.1.0"}},
                "published v0.1.0",
                "/releases",
            ),
            (
                "workflow_run",
                {
                    "workflow_run": {
                        "id": 99,
                        "name": "CI",
                        "head_sha": "1234567",
                        "conclusion": "failure",
                    }
                },
                "CI failed",
                "/actions/runs/99",
            ),
            ("workflow_dispatch", {}, "notification test", ""),
        ]
        for event, fields, expected, suffix in cases:
            with self.subTest(event=event):
                summary, url = notify.message(REPO, event, EVENT | fields).splitlines()
                self.assertIn(expected, summary)
                self.assertEqual(url, "https://github.com/" + REPO + suffix)
                for forbidden in ("private text", "@", "https:", "\u202e"):
                    self.assertNotIn(forbidden, summary)

    def test_merge_is_reported_by_main_push_only(self):
        closed = dict(EVENT, action="closed", pull_request=dict(ITEM, merged=True))
        self.assertIsNone(notify.message(REPO, "pull_request", closed))
        self.assertIsNone(notify.message(REPO, "pull_request", {}))
        push = dict(EVENT, after="abc12345")
        self.assertEqual(
            notify.message(REPO, "push", push, "7"),
            "example/project · alex merged PR #7 into main · abc1234\nhttps://github.com/example/project/pull/7",
        )
        self.assertEqual(
            notify.message(REPO, "push", push, "7/other"),
            notify.message(REPO, "push", push),
        )

    def test_quiet_events(self):
        self.assertIsNone(
            notify.message(
                REPO, "workflow_run", {"workflow_run": {"conclusion": "success"}}
            )
        )
        self.assertIsNone(notify.message(REPO, "push", {"deleted": True}))
        self.assertIsNone(notify.message(REPO, "unknown", {}))

    @patch("notify.http.client.HTTPSConnection")
    def test_delivery(self, connect):
        conn = connect.return_value
        conn.getresponse.return_value.status = 204
        notify.deliver(URL, "hello")
        connect.assert_called_once_with("chat.example.org", None, timeout=12)
        method, path, body, headers = conn.request.call_args.args
        self.assertEqual((method, path), ("POST", "/api/webhooks/42/test-only"))
        self.assertEqual(headers, {"Content-Type": "application/json"})
        self.assertEqual(json.loads(body), {"content": "hello"})
        conn.close.assert_called_once()

    @patch("notify.time.sleep")
    @patch("notify.http.client.HTTPSConnection")
    def test_rate_limit(self, connect, sleep):
        connect.return_value.getresponse.side_effect = [
            Mock(status=429),
            Mock(status=200),
        ]
        notify.deliver(URL, "test")
        sleep.assert_called_once_with(2)

    @patch("notify.http.client.HTTPSConnection")
    def test_no_redirect_or_secret_in_errors(self, connect):
        for invalid in [URL.replace("https:", "http:"), URL + "?x=1", URL + "/extra"]:
            with self.assertRaises(SystemExit) as error:
                notify.deliver(invalid, "test")
            self.assertNotIn("test-only", str(error.exception))
        connect.assert_not_called()
        connect.return_value.getresponse.return_value.status = 307
        with self.assertRaisesRegex(SystemExit, "HTTP 307"):
            notify.deliver(URL, "test")
        connect.assert_called_once()

    @patch.dict(
        "os.environ",
        {
            "GITHUB_EVENT_NAME": "workflow_dispatch",
            "GITHUB_EVENT_PATH": "unused",
            "GITHUB_REPOSITORY": REPO,
            "KALLISTI_WEBHOOK_URL": URL,
        },
    )
    @patch("notify.Path.read_bytes", return_value=b"{}")
    @patch("notify.deliver", side_effect=TimeoutError(URL))
    def test_redact_network_failure(self, deliver, read):
        with self.assertRaises(SystemExit) as error:
            notify.main()
        self.assertNotIn(URL, str(error.exception))
        deliver.assert_called_once()
