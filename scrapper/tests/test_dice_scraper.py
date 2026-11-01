"""
Unit tests for the Dice technology job board scraper.

Validates JSON API response handling, pagination, remote detection,
date parsing, deduplication, and error resilience.
"""

from __future__ import annotations

from datetime import date
from unittest.mock import MagicMock, patch

import pytest

from jobspy.dice import (
    Dice,
    DICE_API_BASE_URL,
    DICE_JOB_DETAIL_URL_TEMPLATE,
    DICE_API_PAGE_SIZE,
)
from jobspy.model import ScraperInput, Site


def make_scraper_input(
    search_term: str = "software engineer",
    is_remote: bool = False,
    results_wanted: int = 5,
) -> ScraperInput:
    """
    Creates a sample ScraperInput for testing Dice.
    """
    input_instance = ScraperInput(
        site_type=[Site.DICE],
        search_term=search_term,
        location="Remote" if is_remote else "United States",
        results_wanted=results_wanted,
        country_indeed="USA",
    )
    setattr(input_instance, "is_remote", is_remote)
    return input_instance


def make_raw_dice_job(
    job_id: str = "dice123",
    title: str = "Staff Backend Engineer",
    company: str = "Cloud Scale Inc",
    location: str = "Austin, TX",
    is_remote: bool = False,
    posted_date: str = "2025-10-15",
) -> dict:
    """
    Builds a mock dictionary mirroring the Seitwhere JSON API payload.
    """
    return {
        "id": job_id,
        "title": title,
        "companyName": company,
        "location": location,
        "isRemote": is_remote,
        "workplaceType": "Remote" if is_remote else "On-site",
        "jobDescription": "Build distributed cloud pipelines using Go and Python.",
        "postedDate": posted_date,
    }


def make_api_response(jobs: list[dict], status_code: int = 200) -> MagicMock:
    """
    Creates a mock HTTP response returning job items in JSON.
    """
    mock_response = MagicMock()
    mock_response.status_code = status_code
    mock_response.json.return_value = {
        "data": jobs,
        "total": len(jobs),
    }
    return mock_response


class TestDiceScraper:
    """
    Test suite for Dice scraper parsing and network handling.
    """

    def test_single_job_parsed_correctly(self):
        """
        Verifies that a valid raw job payload is accurately transformed into a JobPost.
        """
        scraper = Dice()
        raw_job = make_raw_dice_job()
        responses = [make_api_response([raw_job]), make_api_response([])]

        with patch.object(scraper.session, "get", side_effect=responses):
            result = scraper.scrape(make_scraper_input(results_wanted=1))

        assert len(result.jobs) == 1
        job = result.jobs[0]
        assert job.id == "dice123"
        assert job.title == "Staff Backend Engineer"
        assert job.company_name == "Cloud Scale Inc"
        assert job.job_url == DICE_JOB_DETAIL_URL_TEMPLATE.format(job_id="dice123")
        assert job.date_posted == date(2025, 10, 15)
        assert job.is_remote is False

    def test_remote_detection_from_is_remote_flag(self):
        """
        Verifies that isRemote flag causes JobPost to have is_remote set to True.
        """
        scraper = Dice()
        raw_job = make_raw_dice_job(is_remote=True, location="Austin, TX")
        responses = [make_api_response([raw_job]), make_api_response([])]

        with patch.object(scraper.session, "get", side_effect=responses):
            result = scraper.scrape(make_scraper_input(results_wanted=1))

        assert result.jobs[0].is_remote is True

    def test_remote_detection_from_location_string(self):
        """
        Verifies that 'Remote' within location string marks the job as remote.
        """
        scraper = Dice()
        raw_job = make_raw_dice_job(is_remote=False, location="Remote - US Only")
        responses = [make_api_response([raw_job]), make_api_response([])]

        with patch.object(scraper.session, "get", side_effect=responses):
            result = scraper.scrape(make_scraper_input(results_wanted=1))

        assert result.jobs[0].is_remote is True

    def test_pagination_traversal(self):
        """
        Verifies that pagination collects items across multiple API pages.
        """
        scraper = Dice()
        page_one = [make_raw_dice_job(job_id=f"id_{i}") for i in range(DICE_API_PAGE_SIZE)]
        page_two = [make_raw_dice_job(job_id=f"id_{i + DICE_API_PAGE_SIZE}") for i in range(10)]
        responses = [
            make_api_response(page_one),
            make_api_response(page_two),
            make_api_response([]),
        ]

        with patch.object(scraper.session, "get", side_effect=responses):
            result = scraper.scrape(make_scraper_input(results_wanted=60))

        assert len(result.jobs) == 60

    def test_deduplication_of_job_identifiers(self):
        """
        Ensures identical job IDs appearing across pages are deduplicated.
        """
        scraper = Dice()
        duplicate_job = make_raw_dice_job(job_id="dup_100")
        responses = [
            make_api_response([duplicate_job]),
            make_api_response([duplicate_job]),
            make_api_response([]),
        ]

        with patch.object(scraper.session, "get", side_effect=responses):
            result = scraper.scrape(make_scraper_input(results_wanted=5))

        ids = [job.id for job in result.jobs]
        assert ids.count("dup_100") == 1

    def test_http_error_graceful_handling(self):
        """
        Ensures HTTP non-200 returns an empty response without crashing.
        """
        scraper = Dice()
        error_resp = MagicMock()
        error_resp.status_code = 502

        with patch.object(scraper.session, "get", return_value=error_resp):
            result = scraper.scrape(make_scraper_input())

        assert result.jobs == []

    def test_network_exception_handling(self):
        """
        Ensures network level exceptions are handled safely.
        """
        scraper = Dice()

        with patch.object(scraper.session, "get", side_effect=ConnectionResetError("dropped")):
            result = scraper.scrape(make_scraper_input())

        assert result.jobs == []

    def test_missing_title_or_id_skipped(self):
        """
        Ensures malformed jobs lacking an ID or title are skipped cleanly.
        """
        scraper = Dice()
        invalid_no_id = {"title": "No ID"}
        invalid_no_title = {"id": "no_title_id"}
        valid_job = make_raw_dice_job(job_id="valid_clean")
        responses = [
            make_api_response([invalid_no_id, invalid_no_title, valid_job]),
            make_api_response([]),
        ]

        with patch.object(scraper.session, "get", side_effect=responses):
            result = scraper.scrape(make_scraper_input(results_wanted=5))

        assert len(result.jobs) == 1
        assert result.jobs[0].id == "valid_clean"
