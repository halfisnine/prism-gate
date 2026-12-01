import hashlib
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

from dockerhub_publish import publication, publish, verify_artifact


SHA = "a" * 40
REPO = "halfisnine/prism-gate"


class PublicationTests(unittest.TestCase):
    def test_event_boundaries(self):
        cases = [
            ("push", "refs/heads/main", False, REPO, "sha-" + SHA, True),
            ("push", "refs/tags/v1.2.3", False, REPO, "v1.2.3", False),
            ("push", "refs/tags/v1.2.3-rc.1", False, REPO, "v1.2.3-rc.1", False),
            ("workflow_dispatch", "refs/heads/main", True, REPO, "sha-" + SHA, True),
            ("workflow_dispatch", "refs/heads/codex/test", True, REPO, "candidate-" + SHA, False),
            ("workflow_dispatch", "refs/heads/main", False, REPO, None, None),
            ("push", "refs/heads/codex/test", True, REPO, None, None),
            ("pull_request", "refs/heads/main", True, REPO, None, None),
            ("pull_request_target", "refs/heads/main", True, REPO, None, None),
            ("push", "refs/heads/main", True, "fork/prism-gate", None, None),
            ("workflow_dispatch", "refs/heads/other", True, REPO, None, None),
        ]
        for event, ref, requested, repo, tag, latest in cases:
            with self.subTest(event=event, ref=ref, requested=requested, repo=repo):
                plan = publication(event, ref, requested, SHA, repo)
                self.assertEqual(plan and plan["tag"], tag)
                self.assertEqual(plan and plan["latest"], latest)
        for ref in ["refs/tags/version", "refs/tags/v1", "refs/tags/v1.2.3+meta", "refs/tags/v1.2.3;echo-injected"]:
            with self.subTest(ref=ref), self.assertRaises(ValueError):
                publication("push", ref, False, SHA, REPO)

    def fixture(self, directory):
        root = Path(directory)
        checksums = []
        for name in ["build/dev/prismgate", "build/dev/prismgate-image.tar"]:
            target = root / name
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_bytes(name.encode())
            checksums.append(hashlib.sha256(target.read_bytes()).hexdigest() + "  " + name)
        (root / "build/dev/SHA256SUMS").write_text("\n".join(checksums))
        target = root / "docs/evidence/artifacts/pg015/build-manifest.json"
        target.parent.mkdir(parents=True)
        target.write_text(json.dumps({"source_commit": SHA, "image_id": "image-id"}))
        return root

    def test_modified_archive_and_foreign_commit_rejected(self):
        with tempfile.TemporaryDirectory() as folder:
            root = self.fixture(folder)
            with self.assertRaises(ValueError):
                verify_artifact(root, "b" * 40)
            (root / "build/dev/prismgate-image.tar").write_bytes(b"modified")
            with self.assertRaises(ValueError):
                verify_artifact(root, SHA)

    def test_publish_labels_credentials_and_latest(self):
        for current, event, ref in [(True, "push", "refs/heads/main"), (False, "push", "refs/heads/main"), (True, "push", "refs/tags/v1.0.0"), (True, "workflow_dispatch", "refs/heads/codex/test")]:
            with self.subTest(current=current, ref=ref), tempfile.TemporaryDirectory() as folder:
                root = self.fixture(folder)
                calls, configs = [], []

                def docker(args, **kwargs):
                    calls.append((args, kwargs.get("input")))
                    configs.append(kwargs["env"]["DOCKER_CONFIG"])
                    self.assertNotIn("DOCKERHUB_TOKEN", kwargs["env"])
                    self.assertNotIn("GITHUB_TOKEN", kwargs["env"])
                    self.assertNotIn("test-secret", args)
                    output = ""
                    if args[1:3] == ["image", "inspect"]:
                        output = json.dumps([{"Id": "image-id", "Config": {"Labels": {"org.opencontainers.image.revision": SHA}}, "Os": "linux", "Architecture": "amd64"}])
                    if args[1:3] == ["buildx", "imagetools"]:
                        # Buildx 0.30.1's .Manifest result includes the descriptor
                        # digest alongside manifest contents (real output checked).
                        output = json.dumps({"schemaVersion": 2, "mediaType": "application/vnd.oci.image.index.v1+json", "digest": "sha256:" + "b" * 64, "size": 856, "manifests": []})
                    return subprocess.CompletedProcess(args, 0, output, "")

                with patch("dockerhub_publish.subprocess.run", side_effect=docker), patch("dockerhub_publish.main_is_current", return_value=current):
                    result = publish(root, SHA, publication(event, ref, True, SHA, REPO), "vidbin", "test-secret")
                pushed = [args[-1] for args, _ in calls if args[1] == "push"]
                self.assertEqual("vidbin/prism-gate:latest" in pushed, current and ref == "refs/heads/main")
                self.assertTrue(pushed)
                self.assertFalse(any("build" == arg for args, _ in calls for arg in args))
                self.assertTrue(all(not Path(path).exists() for path in configs))
                self.assertEqual([stdin for args, stdin in calls if args[1] == "login"], ["test-secret"])
                self.assertFalse(result["production_deployed"])
                self.assertEqual(result["digest"], "sha256:" + "b" * 64)

    def test_mismatched_loaded_image_cannot_login_or_push(self):
        with tempfile.TemporaryDirectory() as folder:
            root = self.fixture(folder)
            outputs = [subprocess.CompletedProcess([], 0, "", ""), subprocess.CompletedProcess([], 0, json.dumps([{"Id": "wrong", "Config": {"Labels": {}}, "Os": "linux", "Architecture": "amd64"}]), "")]
            with patch("dockerhub_publish.subprocess.run", side_effect=outputs) as run, self.assertRaises(ValueError):
                publish(root, SHA, publication("push", "refs/heads/main", False, SHA, REPO), "vidbin", "test-secret")
            self.assertEqual(run.call_count, 2)


if __name__ == "__main__":
    unittest.main()
