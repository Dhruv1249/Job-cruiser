"""
Unit tests for the Microsoft Careers scraper.

Validates JSON response parsing, pagination, date extraction, remote detection,
country code resolution, and graceful handling of HTTP errors.
"""

from __future__ import annotations

import json
from datetime import date
from unittest.mock import MagicMock, patch

import pytest

from jobspy.microsoft import (
    Microsoft,
    MICROSOFT_CAREERS_API_BASE,
    MICROSOFT_SUPPORTED_COUNTRY_CODES,
    MICROSOFT_JOB_DETAIL_URL_TEMPLATE,
    MICROSOFT_DEFAULT_COUNTRY_CODE,
)
from jobspy.model import ScraperInput, Site


def make_scraper_input(search_term: str = "software", location: str = "india", results_wanted: int = 5) -> ScraperInput:
    return ScraperInput(
        site_type=[Site.MICROSOFT],
        search_term=search_term,
        location=location,
        results_wanted=results_wanted,
        country_indeed="India",
    )


def make_raw_job(job_id: str = "1234567", title: str = "Software Engineer", location: str = "India, Hyderabad") -> dict:
    return {
        "jobId": job_id,
        "title": title,
        "properties": {
            "primaryLocation": location,
            "description": "<p>Build great things.</p>",
            "postedDate": "2025-10-01",
        },
    }


def make_api_response(jobs: list[dict]) -> MagicMock:
    mock_response = MagicMock()
    mock_response.status_code = 200
    mock_response.json.return_value = {
        "operationResult": {
            "result": {
                "jobs": jobs,
            }
        }
    }
    return mock_response


class TestMicrosoftCountryCodeResolution:
    def test_known_location_resolves_to_correct_code(self):
        assert MICROSOFT_SUPPORTED_COUNTRY_CODES["india"] == "IN"
        assert MICROSOFT_SUPPORTED_COUNTRY_CODES["usa"] == "US"
        assert MICROSOFT_SUPPORTED_COUNTRY_CODES["united kingdom"] == "GB"

    def test_unknown_location_falls_back_to_default(self):
        assert MICROSOFT_DEFAULT_COUNTRY_CODE == "IN"


class TestMicrosoftScraper:
    def test_single_page_result_parsed_correctly(self):
        scraper = Microsoft()
        raw_job = make_raw_job()
        mock_response = make_api_response([raw_job])

        with patch.object(scraper.session, "get", side_effect=[mock_response, make_api_response([])]) as mock_get:
            result = scraper.scrape(make_scraper_input(results_wanted=1))

        assert len(result.jobs) == 1
        job = result.jobs[0]
        assert job.id == "1234567"
        assert job.title == "Software Engineer"
        assert job.company_name == "Microsoft"
        assert job.job_url == MICROSOFT_JOB_DETAIL_URL_TEMPLATE.format(job_id="1234567")

    def test_date_parsed_from_properties(self):
        scraper = Microsoft()
        raw_job = make_raw_job()
        mock_response = make_api_response([raw_job])

        with patch.object(scraper.session, "get", side_effect=[mock_response, make_api_response([])]):
            result = scraper.scrape(make_scraper_input(results_wanted=1))

        assert result.jobs[0].date_posted == date(2025, 10, 1)

    def test_remote_job_detected_from_location(self):
        scraper = Microsoft()
        raw_job = make_raw_job(location="Remote, Worldwide")
        mock_response = make_api_response([raw_job])

        with patch.object(scraper.session, "get", side_effect=[mock_response, make_api_response([])]):
            result = scraper.scrape(make_scraper_input(results_wanted=1))

        assert result.jobs[0].is_remote is True

    def test_remote_job_detected_from_title(self):
        scraper = Microsoft()
        raw_job = make_raw_job(title="Remote Software Engineer", location="India")
        mock_response = make_api_response([raw_job])

        with patch.object(scraper.session, "get", side_effect=[mock_response, make_api_response([])]):
            result = scraper.scrape(make_scraper_input(results_wanted=1))

        assert result.jobs[0].is_remote is True

    def test_pagination_collects_across_pages(self):
        scraper = Microsoft()
        page_one = [make_raw_job(job_id=str(i)) for i in range(20)]
        page_two = [make_raw_job(job_id=str(i + 20)) for i in range(5)]
        responses = [
            make_api_response(page_one),
            make_api_response(page_two),
            make_api_response([]),
        ]

        with patch.object(scraper.session, "get", side_effect=responses):
            result = scraper.scrape(make_scraper_input(results_wanted=25))

        assert len(result.jobs) == 25

    def test_deduplication_across_pages(self):
        scraper = Microsoft()
        duplicate_job = make_raw_job(job_id="999")
        responses = [
            make_api_response([duplicate_job]),
            make_api_response([duplicate_job]),
            make_api_response([]),
        ]

        with patch.object(scraper.session, "get", side_effect=responses):
            result = scraper.scrape(make_scraper_input(results_wanted=5))

        ids = [j.id for j in result.jobs]
        assert ids.count("999") == 1

    def test_http_error_returns_empty(self):
        scraper = Microsoft()
        error_response = MagicMock()
        error_response.status_code = 403

        with patch.object(scraper.session, "get", return_value=error_response):
            result = scraper.scrape(make_scraper_input())

        assert result.jobs == []

    def test_network_exception_returns_empty(self):
        scraper = Microsoft()

        with patch.object(scraper.session, "get", side_effect=ConnectionError("timeout")):
            result = scraper.scrape(make_scraper_input())

        assert result.jobs == []

    def test_empty_api_response_returns_empty(self):
        scraper = Microsoft()

        with patch.object(scraper.session, "get", return_value=make_api_response([])):
            result = scraper.scrape(make_scraper_input())

        assert result.jobs == []

    def test_malformed_json_returns_empty(self):
        scraper = Microsoft()
        bad_response = MagicMock()
        bad_response.status_code = 200
        bad_response.json.side_effect = ValueError("bad json")

        with patch.object(scraper.session, "get", return_value=bad_response):
            result = scraper.scrape(make_scraper_input())

        assert result.jobs == []

    def test_job_missing_id_is_skipped(self):
        scraper = Microsoft()
        bad_job = {"title": "No ID Job", "properties": {}}
        good_job = make_raw_job(job_id="42")
        responses = [make_api_response([bad_job, good_job]), make_api_response([])]

        with patch.object(scraper.session, "get", side_effect=responses):
            result = scraper.scrape(make_scraper_input(results_wanted=5))

        assert len(result.jobs) == 1
        assert result.jobs[0].id == "42"

    def test_results_capped_at_results_wanted(self):
        scraper = Microsoft()
        page_one = [make_raw_job(job_id=str(i)) for i in range(20)]
        responses = [make_api_response(page_one)]

        with patch.object(scraper.session, "get", side_effect=responses):
            result = scraper.scrape(make_scraper_input(results_wanted=3))

        assert len(result.jobs) == 3
