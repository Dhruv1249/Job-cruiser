"""
Unit tests for Workday concurrency, timeout, retry, and pre-detail location filtering configuration.
"""

import importlib
import os
import unittest
from pathlib import Path
from unittest.mock import Mock, patch

from jobspy.model import JobPost, JobResponse, Location


class TestWorkdayConfiguration(unittest.TestCase):
    """
    Validates environment-driven Workday settings in config.py.
    """

    def test_workday_config_defaults_and_overrides(self):
        """
        Ensures Workday concurrency and timeout settings expose defaults and respect env overrides.
        """
        base_env = {
            "BACKEND_API_URL": "http://localhost:8080/api",
            "INGEST_API_KEY": "test-ingest-key",
            "GEMINI_API_KEY": "test-gemini-key",
        }
        with patch.dict(os.environ, base_env, clear=True):
            with patch.object(Path, "exists", return_value=False):
                import config
                importlib.reload(config)
                self.assertEqual(config.WORKDAY_MAX_CONCURRENCY, 8)
                self.assertEqual(config.WORKDAY_BOARD_TIMEOUT_SECONDS, 120.0)
                self.assertEqual(config.WORKDAY_REQUEST_TIMEOUT_SECONDS, 15)
                self.assertEqual(config.WORKDAY_DETAIL_TIMEOUT_SECONDS, 10)
                self.assertEqual(config.WORKDAY_RETRY_TOTAL, 2)
                self.assertEqual(config.WORKDAY_RETRY_BACKOFF_MAX_SECONDS, 10.0)
                self.assertEqual(config.WORKDAY_RETRY_DELAY_SECONDS, 1.0)
                self.assertEqual(config.WORKDAY_PACE_DELAY_SECONDS, 0.2)
                self.assertEqual(config.WORKDAY_RESULTS_WANTED, 100)

        override_env = {
            **base_env,
            "WORKDAY_MAX_CONCURRENCY": "6",
            "WORKDAY_BOARD_TIMEOUT_SECONDS": "90",
            "WORKDAY_REQUEST_TIMEOUT_SECONDS": "12",
            "WORKDAY_DETAIL_TIMEOUT_SECONDS": "7",
            "WORKDAY_RETRY_TOTAL": "1",
            "WORKDAY_RETRY_BACKOFF_MAX_SECONDS": "5",
            "WORKDAY_RETRY_DELAY_SECONDS": "0.5",
            "WORKDAY_PACE_DELAY_SECONDS": "0.1",
            "WORKDAY_RESULTS_WANTED": "60",
        }
        with patch.dict(os.environ, override_env, clear=True):
            with patch.object(Path, "exists", return_value=False):
                import config
                importlib.reload(config)
                self.assertEqual(config.WORKDAY_MAX_CONCURRENCY, 6)
                self.assertEqual(config.WORKDAY_BOARD_TIMEOUT_SECONDS, 90.0)
                self.assertEqual(config.WORKDAY_REQUEST_TIMEOUT_SECONDS, 12)
                self.assertEqual(config.WORKDAY_DETAIL_TIMEOUT_SECONDS, 7)
                self.assertEqual(config.WORKDAY_RETRY_TOTAL, 1)
                self.assertEqual(config.WORKDAY_RETRY_BACKOFF_MAX_SECONDS, 5.0)
                self.assertEqual(config.WORKDAY_RETRY_DELAY_SECONDS, 0.5)
                self.assertEqual(config.WORKDAY_PACE_DELAY_SECONDS, 0.1)
                self.assertEqual(config.WORKDAY_RESULTS_WANTED, 60)


class TestWorkdayOrchestration(unittest.TestCase):
    """
    Validates process_company Workday handling uses bounded direct Workday scraper instances.
    """

    def test_process_company_workday_uses_direct_scraper_with_bounds(self):
        """
        Verify process_company instantiates Workday directly with timeouts, Retry-After disabled,
        and an in-scope location filter instead of routing through scrape_jobs.
        """
        import scrape_all

        sample_job = JobPost(
            id="JR99",
            title="Platform Engineer",
            company_name="Acme",
            job_url="https://acme.wd5.myworkdayjobs.com/en-US/careers/job/Bengaluru/Platform_JR99",
            location=Location(country="Bengaluru, India"),
            description="Kubernetes and Go",
            is_remote=False,
        )
        mock_workday_instance = Mock()
        mock_workday_instance.scrape.return_value = JobResponse(jobs=[sample_job])

        with patch.object(scrape_all, "Workday", return_value=mock_workday_instance) as workday_cls, \
             patch.object(scrape_all, "scrape_jobs") as scrape_jobs_mock, \
             patch.object(scrape_all, "stream_ingest_jobs") as ingest_mock, \
             patch.object(scrape_all.time, "sleep"):
            result = scrape_all.process_company("acme.wd5.myworkdayjobs.careers", "workday", "run-123")

        scrape_jobs_mock.assert_not_called()
        workday_cls.assert_called_once()
        init_kwargs = workday_cls.call_args.kwargs
        self.assertFalse(init_kwargs["respect_retry_after_header"])
        self.assertEqual(init_kwargs["max_duration_seconds"], scrape_all.WORKDAY_BOARD_TIMEOUT_SECONDS)
        self.assertEqual(init_kwargs["request_timeout"], scrape_all.WORKDAY_REQUEST_TIMEOUT_SECONDS)
        self.assertEqual(init_kwargs["detail_timeout"], scrape_all.WORKDAY_DETAIL_TIMEOUT_SECONDS)
        self.assertEqual(init_kwargs["retry_total"], scrape_all.WORKDAY_RETRY_TOTAL)
        self.assertEqual(init_kwargs["retry_backoff_max"], scrape_all.WORKDAY_RETRY_BACKOFF_MAX_SECONDS)
        location_filter = init_kwargs["location_filter"]
        self.assertTrue(location_filter("Bengaluru, India", False))
        self.assertTrue(location_filter("Anywhere", True))
        self.assertFalse(location_filter("Columbus, OH", False))

        self.assertEqual(result["status"], "success")
        self.assertEqual(len(result["jobs"]), 1)
        self.assertEqual(result["jobs"][0]["title"], "Platform Engineer")
        ingest_mock.assert_called_once()

    def test_process_company_workday_handles_scraper_exception(self):
        """
        Verify process_company returns failed status cleanly when direct Workday scrape raises.
        """
        import scrape_all

        mock_workday_instance = Mock()
        mock_workday_instance.scrape.side_effect = RuntimeError("network boom")

        with patch.object(scrape_all, "Workday", return_value=mock_workday_instance), \
             patch.object(scrape_all.time, "sleep"):
            result = scrape_all.process_company("broken.wd5.myworkdayjobs.careers", "workday", "run-456")

        self.assertEqual(result["status"], "failed")
        self.assertEqual(result["jobs"], [])

    def test_workday_semaphore_capacity_matches_config(self):
        """
        Verify WORKDAY_RATE_LIMIT_SEMAPHORE allows WORKDAY_MAX_CONCURRENCY concurrent holders.
        """
        import scrape_all

        acquired_count = 0
        try:
            while scrape_all.WORKDAY_RATE_LIMIT_SEMAPHORE.acquire(blocking=False):
                acquired_count += 1
        finally:
            for _ in range(acquired_count):
                scrape_all.WORKDAY_RATE_LIMIT_SEMAPHORE.release()

        self.assertEqual(acquired_count, max(1, scrape_all.WORKDAY_MAX_CONCURRENCY))
        self.assertGreater(acquired_count, 2)
