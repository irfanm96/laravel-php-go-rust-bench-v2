"""python3 deploy/agent_test.py"""
import os
import tempfile
import unittest
from unittest import mock

import agent


class AgentTest(unittest.TestCase):
    def test_usage_leaves_out_stopped_applications(self):
        with tempfile.TemporaryDirectory() as d:
            os.mkdir(d + "/go.service")
            for path, text in (("stat", "cpu  100 0 50 800 50 0 0 0 0 0\n"),
                               ("go.service/memory.stat", "anon 1000\nfile 5000\nshmem 24\n"),
                               ("go.service/cpu.stat", "usage_usec 77\nuser_usec 50\n")):
                with open(os.path.join(d, path), "w") as f:
                    f.write(text)
            got = agent.usage({"go": "go.service", "rust": "rust.service"}, d, d + "/stat")
        self.assertEqual(got, {"apps": {"go": {"memory_bytes": 1024, "cpu_usec": 77}}, "cpu_total": 1000, "cpu_busy": 150})

    def test_switch_stops_the_others_first(self):
        calls = []
        with mock.patch.object(agent, "systemctl", lambda *a: calls.append(a)), mock.patch.object(agent.subprocess, "run"):
            agent.switch({"php": "p", "go": "g", "rust": "r"}, ["go"])
        self.assertEqual(calls, [("stop", "p", "r"), ("start", "g")])


unittest.main()
