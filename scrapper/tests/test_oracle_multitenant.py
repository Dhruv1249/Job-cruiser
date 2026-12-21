"""
Unit tests for Oracle Cloud HCM multi-tenant scraper and site resolution.

Validates site number probing from redirect URLs and HTML text, in-memory caching
of site numbers across concurrent calls, and tenant scraping with location filtering.
"""

from __future__ import annotations

from unittest.mock import MagicMock, patch

import pytest

from scrape_all import (
    probe_oracle_cloud_site_number,
    resolve_oracle_site_number,
    scrape_single_oracle_cloud_tenant,
    ORACLE_SITE_NUMBER_CACHE,
    ORACLE_SITE_CACHE_LOCK,
)
from jobspy.model import JobPost, JobResponse, Location


@pytest.fixture(autouse=True)
def clear_oracle_site_cache():
    """
    Clears the Oracle site number cache before and after every test execution.
    """
    with ORACLE_SITE_CACHE_LOCK:
        ORACLE_SITE_NUMBER_CACHE.clear()
    yield
    with ORACLE_SITE_CACHE_LOCK:
        ORACLE_SITE_NUMBER_CACHE.clear()


class TestOracleSiteNumberProbing:
    """
    Test suite verifying site number discovery from Oracle Cloud portal URLs.
    """

    def test_probe_extracts_site_number_from_redirect_url(self):
        """
        Verifies regex extraction of CX_XXXX when present in the redirected URL.
        """
        mock_response = MagicMock()
        mock_response.url = "https://jpmc.fa.oraclecloud.com/hcmUI/CandidateExperience/en/sites/CX_1001"
        mock_response.status_code = 200

        with patch("scrape_all.HTTP_PROBE_SESSION.get", return_value=mock_response):
            discovered = probe_oracle_cloud_site_number("jpmc")

        assert discovered == "CX_1001"

    def test_probe_extracts_site_number_from_html_text(self):
        """
        Verifies regex extraction from response body when redirect URL does not include site.
        """
        mock_response = MagicMock()
        mock_response.url = "https://bofa.fa.oraclecloud.com/hcmUI/CandidateExperience/en/home"
        mock_response.status_code = 200
        mock_response.text = 'var siteConfig = {"url": "/sites/CX_2002"};'

        with patch("scrape_all.HTTP_PROBE_SESSION.get", return_value=mock_response):
            discovered = probe_oracle_cloud_site_number("bofa")

        assert discovered == "CX_2002"

    def test_probe_returns_none_on_network_failure(self):
        """
        Verifies probe returns None safely on network exceptions without crashing.
        """
        with patch("scrape_all.HTTP_PROBE_SESSION.get", side_effect=TimeoutError("connect timeout")):
            discovered = probe_oracle_cloud_site_number("unreachable_tenant")

        assert discovered is None


class TestOracleSiteNumberCache:
    """
    Test suite verifying caching behavior for resolved Oracle site numbers.
    """

    def test_cache_miss_calls_probe_and_stores_result(self):
        """
        Verifies probe is invoked on initial cache miss and the result is retained.
        """
        with patch("scrape_all.probe_oracle_cloud_site_number", return_value="CX_3003") as mock_probe:
            resolved = resolve_oracle_site_number("wellsfargo", "CX_1001")

        assert resolved == "CX_3003"
        assert mock_probe.call_count == 1
        assert ORACLE_SITE_NUMBER_CACHE["wellsfargo"] == "CX_3003"

    def test_cache_hit_bypasses_probe(self):
        """
        Verifies subsequent calls for the same tenant reuse the cached value.
        """
        with ORACLE_SITE_CACHE_LOCK:
            ORACLE_SITE_NUMBER_CACHE["goldmansachs"] = "CX_9999"

        with patch("scrape_all.probe_oracle_cloud_site_number") as mock_probe:
            resolved = resolve_oracle_site_number("goldmansachs", "CX_1001")

        assert resolved == "CX_9999"
        mock_probe.assert_not_called()

    def test_failed_probe_falls_back_to_default(self):
        """
        Verifies fallback default is returned and cached when probing returns None.
        """
        with patch("scrape_all.probe_oracle_cloud_site_number", return_value=None):
            resolved = resolve_oracle_site_number("unknown_tenant", "CX_1001")

        assert resolved == "CX_1001"
        assert ORACLE_SITE_NUMBER_CACHE["unknown_tenant"] == "CX_1001"


class TestOracleSingleTenantScraper:
    """
    Test suite verifying tenant level scraping, normalization, and ingestion.
    """

    def test_in_scope_jobs_extracted_and_streamed(self):
        """
        Verifies in-scope jobs are normalized, ingested, and telemetry callback is notified.
        """
        tenant_config = {
            "tenant": "jpmc",
            "site_number": "CX_1001",
            "company": "JPMorgan Chase",
        }
        mock_job = JobPost(
            id="req_101",
            title="Senior Python Engineer",
            company_name="JPMorgan Chase",
            job_url="https://jpmc.fa.oraclecloud.com/job/101",
            location=Location(country="Bengaluru, India"),
            description="Build trading platform microservices.",
        )
        mock_response = JobResponse(jobs=[mock_job])
        mock_callback = MagicMock()

        with patch("scrape_all.OracleCloud") as mock_oracle_cls, \
             patch("scrape_all.stream_ingest_jobs") as mock_stream:
            mock_instance = MagicMock()
            mock_instance.scrape.return_value = mock_response
            mock_oracle_cls.return_value = mock_instance

            jobs = scrape_single_oracle_cloud_tenant(
                tenant_config=tenant_config,
                keyword="python",
                run_id="run_test_123",
                source_stats_callback=mock_callback,
            )

        assert len(jobs) == 1
        assert jobs[0]["title"] == "Senior Python Engineer"
        mock_callback.assert_called_once()
        mock_stream.assert_called_once_with(jobs, "run_test_123")

    def test_out_of_scope_jobs_filtered_out(self):
        """
        Verifies out-of-scope locations are dropped from the extracted jobs.
        """
        tenant_config = {
            "tenant": "jpmc",
            "site_number": "CX_1001",
            "company": "JPMorgan Chase",
        }
        mock_job = JobPost(
            id="req_202",
            title="Office Manager",
            company_name="JPMorgan Chase",
            job_url="https://jpmc.fa.oraclecloud.com/job/202",
            location=Location(country="Sydney, Australia"),
            description="Manage office logistics.",
        )
        mock_response = JobResponse(jobs=[mock_job])
        mock_callback = MagicMock()

        with patch("scrape_all.OracleCloud") as mock_oracle_cls, \
             patch("scrape_all.stream_ingest_jobs") as mock_stream:
            mock_instance = MagicMock()
            mock_instance.scrape.return_value = mock_response
            mock_oracle_cls.return_value = mock_instance

            jobs = scrape_single_oracle_cloud_tenant(
                tenant_config=tenant_config,
                keyword="python",
                run_id="run_test_123",
                source_stats_callback=mock_callback,
            )

        assert len(jobs) == 0
        mock_stream.assert_not_called()

    def test_tenant_scraping_exception_handled_cleanly(self):
        """
        Verifies exceptions during tenant scraping are caught and telemetry reports failure.
        """
        tenant_config = {
            "tenant": "deloitte",
            "site_number": "CX_1001",
            "company": "Deloitte",
        }
        mock_callback = MagicMock()

        with patch("scrape_all.OracleCloud", side_effect=RuntimeError("Oracle API 500")):
            jobs = scrape_single_oracle_cloud_tenant(
                tenant_config=tenant_config,
                keyword="cloud",
                run_id=None,
                source_stats_callback=mock_callback,
            )

        assert jobs == []
        mock_callback.assert_called_once()
        args, _ = mock_callback.call_args
        assert args[1] == 0
        assert "Oracle API 500" in args[3]

    def test_unreachable_oracle_tenant_short_circuits_subsequent_calls(self):
        """
        Verifies unreachable Oracle Cloud hosts are cached once and skipped on subsequent keywords.
        """
        from scrape_all import UNREACHABLE_ORACLE_HOSTS, ORACLE_CLOUD_TENANTS
        with ORACLE_SITE_CACHE_LOCK:
            UNREACHABLE_ORACLE_HOSTS.clear()
        tenant_cfg = {"tenant": "deadcorp", "site_number": "CX_1001", "company": "DeadCorp"}
        cb = MagicMock()
        with patch("scrape_all.OracleCloud") as mock_oracle_cls:
            mock_oracle_cls.return_value.scrape.side_effect = ConnectionError("DNS fail")
            scrape_single_oracle_cloud_tenant(tenant_cfg, "software engineer", None, cb)
            scrape_single_oracle_cloud_tenant(tenant_cfg, "backend engineer", None, cb)
        assert mock_oracle_cls.call_count == 1
        active_tenants = {item["tenant"] for item in ORACLE_CLOUD_TENANTS}
        assert "jpmc" in active_tenants
        assert "oracle" in active_tenants
        assert "wipro" not in active_tenants
