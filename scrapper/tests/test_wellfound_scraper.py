"""
Unit tests for the Wellfound startup job board scraper.

Validates Inertia.js data-page JSON extraction, multi-endpoint traversal, remote
detection, date parsing, deduplication, and graceful fallback on HTTP errors or
missing page payload.
"""

from __future__ import annotations

import json
from datetime import date
from unittest.mock import MagicMock, patch

import pytest

from jobspy.wellfound import Wellfound, WELLFOUND_BASE_URL, WELLFOUND_TARGET_ROLE_ENDPOINTS
from jobspy.model import ScraperInput, Site


def make_scraper_input(results_wanted: int = 5) -> ScraperInput:
    return ScraperInput(
        site_type=[Site.WELLFOUND],
        search_term="backend engineer",
        location="Remote",
        results_wanted=results_wanted,
        country_indeed="USA",
    )


def make_posting(
    posting_id: str = "abc123",
    title: str = "Backend Engineer",
    company: str = "Acme Corp",
    location: str = "Remote",
    remote: bool = True,
    created_at: str = "2025-09-15",
) -> dict:
    return {
        "id": posting_id,
        "title": title,
        "startup": {"name": company},
        "jobUrl": f"/jobs/{posting_id}",
        "locationNames": location,
        "remote": remote,
        "createdAt": created_at,
        "description": "Build scalable systems.",
        "compensation": "$120k-$160k",
        "equityRange": "0.1%-0.5%",
    }


def make_inertia_html(postings: list[dict]) -> str:
    page_payload = {"props": {"jobPostings": postings}}
    payload_json = json.dumps(page_payload).replace('"', "&quot;")
    return f'<html><body><div data-page="{payload_json}"></div></body></html>'


def make_ok_response(postings: list[dict]) -> MagicMock:
    mock_resp = MagicMock()
    mock_resp.status_code = 200
    mock_resp.text = make_inertia_html(postings)
    return mock_resp


def make_error_response(status_code: int = 403) -> MagicMock:
    mock_resp = MagicMock()
    mock_resp.status_code = status_code
    return mock_resp


class TestWellfoundInertiaExtraction:
    def test_single_posting_extracted_correctly(self):
        scraper = Wellfound()
        posting = make_posting()
        responses = [make_ok_response([posting])] + [make_error_response(404)] * (len(WELLFOUND_TARGET_ROLE_ENDPOINTS) - 1)

        with patch.object(scraper.session, "get", side_effect=responses):
            result = scraper.scrape(make_scraper_input(results_wanted=1))

        assert len(result.jobs) == 1
        job = result.jobs[0]
        assert job.id == "abc123"
        assert job.title == "Backend Engineer"
        assert job.company_name == "Acme Corp"
        assert job.job_url == f"{WELLFOUND_BASE_URL}/jobs/abc123"
        assert job.is_remote is True

    def test_date_parsed_from_created_at(self):
        scraper = Wellfound()
        posting = make_posting(created_at="2025-09-15")
        responses = [make_ok_response([posting])] + [make_error_response(404)] * (len(WELLFOUND_TARGET_ROLE_ENDPOINTS) - 1)

        with patch.object(scraper.session, "get", side_effect=responses):
            result = scraper.scrape(make_scraper_input(results_wanted=1))

        assert result.jobs[0].date_posted == date(2025, 9, 15)

    def test_remote_flag_from_posting_field(self):
        scraper = Wellfound()
        posting = make_posting(remote=True, location="New York")
        responses = [make_ok_response([posting])] + [make_error_response()] * (len(WELLFOUND_TARGET_ROLE_ENDPOINTS) - 1)

        with patch.object(scraper.session, "get", side_effect=responses):
            result = scraper.scrape(make_scraper_input(results_wanted=1))

        assert result.jobs[0].is_remote is True

    def test_remote_detected_from_location_string(self):
        scraper = Wellfound()
        posting = make_posting(remote=False, location="Remote / US")
        responses = [make_ok_response([posting])] + [make_error_response()] * (len(WELLFOUND_TARGET_ROLE_ENDPOINTS) - 1)

        with patch.object(scraper.session, "get", side_effect=responses):
            result = scraper.scrape(make_scraper_input(results_wanted=1))

        assert result.jobs[0].is_remote is True

    def test_deduplication_across_endpoints(self):
        scraper = Wellfound()
        duplicate_posting = make_posting(posting_id="dup999")
        responses = [make_ok_response([duplicate_posting])] * len(WELLFOUND_TARGET_ROLE_ENDPOINTS)

        with patch.object(scraper.session, "get", side_effect=responses):
            result = scraper.scrape(make_scraper_input(results_wanted=10))

        ids = [j.id for j in result.jobs]
        assert ids.count("dup999") == 1

    def test_collects_from_multiple_endpoints(self):
        scraper = Wellfound()
        postings_per_endpoint = [[make_posting(posting_id=str(i))] for i in range(len(WELLFOUND_TARGET_ROLE_ENDPOINTS))]
        responses = [make_ok_response(postings) for postings in postings_per_endpoint]

        with patch.object(scraper.session, "get", side_effect=responses):
            result = scraper.scrape(make_scraper_input(results_wanted=100))

        assert len(result.jobs) == len(WELLFOUND_TARGET_ROLE_ENDPOINTS)

    def test_results_capped_at_results_wanted(self):
        scraper = Wellfound()
        many_postings = [make_posting(posting_id=str(i)) for i in range(50)]
        responses = [make_ok_response(many_postings)] + [make_error_response()] * (len(WELLFOUND_TARGET_ROLE_ENDPOINTS) - 1)

        with patch.object(scraper.session, "get", side_effect=responses):
            result = scraper.scrape(make_scraper_input(results_wanted=3))

        assert len(result.jobs) == 3

    def test_missing_data_page_element_skips_endpoint(self):
        scraper = Wellfound()
        no_inertia_response = MagicMock()
        no_inertia_response.status_code = 200
        no_inertia_response.text = "<html><body><div>No data-page here</div></body></html>"
        valid_response = make_ok_response([make_posting(posting_id="valid1")])
        responses = [no_inertia_response, valid_response] + [make_error_response()] * (len(WELLFOUND_TARGET_ROLE_ENDPOINTS) - 2)

        with patch.object(scraper.session, "get", side_effect=responses):
            result = scraper.scrape(make_scraper_input(results_wanted=5))

        assert len(result.jobs) == 1
        assert result.jobs[0].id == "valid1"

    def test_http_error_endpoint_skipped(self):
        scraper = Wellfound()
        responses = [make_error_response(500)] + [make_ok_response([make_posting(posting_id="ok1")])] + [make_error_response()] * (len(WELLFOUND_TARGET_ROLE_ENDPOINTS) - 2)

        with patch.object(scraper.session, "get", side_effect=responses):
            result = scraper.scrape(make_scraper_input(results_wanted=5))

        assert len(result.jobs) == 1
        assert result.jobs[0].id == "ok1"

    def test_network_exception_on_endpoint_skipped(self):
        scraper = Wellfound()
        valid_response = make_ok_response([make_posting(posting_id="safe1")])
        responses_iter = [ConnectionError("timeout"), valid_response] + [make_error_response()] * (len(WELLFOUND_TARGET_ROLE_ENDPOINTS) - 2)

        with patch.object(scraper.session, "get", side_effect=responses_iter):
            result = scraper.scrape(make_scraper_input(results_wanted=5))

        assert len(result.jobs) == 1

    def test_posting_without_id_skipped(self):
        scraper = Wellfound()
        no_id_posting = {
            "title": "Mystery Job",
            "startup": {"name": "Ghost Co"},
            "locationNames": "Remote",
        }
        valid_posting = make_posting(posting_id="valid2")
        responses = [make_ok_response([no_id_posting, valid_posting])] + [make_error_response()] * (len(WELLFOUND_TARGET_ROLE_ENDPOINTS) - 1)

        with patch.object(scraper.session, "get", side_effect=responses):
            result = scraper.scrape(make_scraper_input(results_wanted=5))

        assert len(result.jobs) == 1
        assert result.jobs[0].id == "valid2"

    def test_posting_without_title_skipped(self):
        scraper = Wellfound()
        no_title_posting = {"id": "notitle99", "startup": {"name": "Foo"}, "locationNames": "Remote"}
        valid_posting = make_posting(posting_id="with_title")
        responses = [make_ok_response([no_title_posting, valid_posting])] + [make_error_response()] * (len(WELLFOUND_TARGET_ROLE_ENDPOINTS) - 1)

        with patch.object(scraper.session, "get", side_effect=responses):
            result = scraper.scrape(make_scraper_input(results_wanted=5))

        assert len(result.jobs) == 1
        assert result.jobs[0].id == "with_title"

    def test_all_endpoints_fail_returns_empty(self):
        scraper = Wellfound()
        responses = [make_error_response(500)] * len(WELLFOUND_TARGET_ROLE_ENDPOINTS)

        with patch.object(scraper.session, "get", side_effect=responses):
            result = scraper.scrape(make_scraper_input())

        assert result.jobs == []
