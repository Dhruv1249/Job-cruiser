"""
Unit tests for the SAP SuccessFactors ATS scraper.

Validates OData v2 JSON response parsing, Career Portal API fallback,
date parsing, location extraction, and HTTP error handling.
"""

from __future__ import annotations

from datetime import date
from unittest.mock import MagicMock, patch

import pytest

from jobspy.successfactors import (
    SuccessFactors,
    SF_ODATA_URL_TEMPLATE,
    SF_CAREER_API_URL_TEMPLATE,
    SF_JOB_URL_TEMPLATE,
)
from jobspy.model import ScraperInput, Site


def make_scraper_input(
    company_slug: str = "siemens",
    location: str = "",
    is_remote: bool = False,
    results_wanted: int = 10,
) -> ScraperInput:
    """
    Constructs a ScraperInput for testing the SuccessFactors scraper.
    """
    input_instance = ScraperInput(
        site_type=[Site.SUCCESSFACTORS],
        search_term=company_slug,
        location=location,
        results_wanted=results_wanted,
        country_indeed="Germany",
    )
    setattr(input_instance, "is_remote", is_remote)
    return input_instance


def make_odata_payload(jobs: list[dict]) -> dict:
    """
    Constructs an OData v2 response wrapper.
    """
    return {
        "d": {
            "results": jobs
        }
    }


def make_career_api_payload(jobs: list[dict]) -> dict:
    """
    Constructs a Career Portal REST API response wrapper.
    """
    return {
        "jobs": jobs
    }


class TestSuccessFactorsScraper:
    """
    Test suite verifying SAP SuccessFactors OData and Career API fallback paths.
    """

    def test_odata_primary_endpoint_success(self):
        """
        Verifies that when OData endpoint responds with 200, jobs are extracted correctly.
        """
        scraper = SuccessFactors()
        raw_items = [
            {
                "jobReqId": "req_888",
                "jobTitle": "Lead Cloud Architect",
                "city": "Munich",
                "country": "Germany",
                "department": "Digital Industries",
                "jobStartDate": "2025-11-01T00:00:00",
                "description": "Lead the enterprise cloud migration strategy.",
            }
        ]

        mock_response = MagicMock()
        mock_response.status_code = 200
        mock_response.json.return_value = make_odata_payload(raw_items)

        with patch.object(scraper.session, "get", return_value=mock_response):
            result = scraper.scrape(make_scraper_input(company_slug="siemens"))

        assert len(result.jobs) == 1
        job = result.jobs[0]
        assert job.id == "req_888"
        assert job.title == "Lead Cloud Architect"
        assert job.company_name == "Siemens"
        assert job.date_posted == date(2025, 11, 1)
        assert "Munich, Germany" in str(job.location)
        assert "Digital Industries" in job.description

    def test_career_api_fallback_when_odata_fails(self):
        """
        Verifies that when OData returns 404 or fails, Career API fallback is triggered.
        """
        scraper = SuccessFactors()

        odata_failed_response = MagicMock()
        odata_failed_response.status_code = 404

        career_raw_jobs = [
            {
                "jobId": "career_777",
                "jobTitle": "Senior Automation Engineer",
                "location": "Berlin, Germany",
                "description": "Design test automation pipelines.",
                "applyUrl": "https://bosch.successfactors.com/apply/777",
            }
        ]
        career_success_response = MagicMock()
        career_success_response.status_code = 200
        career_success_response.json.return_value = make_career_api_payload(career_raw_jobs)

        with patch.object(scraper.session, "get", side_effect=[odata_failed_response, career_success_response]):
            result = scraper.scrape(make_scraper_input(company_slug="bosch"))

        assert len(result.jobs) == 1
        job = result.jobs[0]
        assert job.id == "career_777"
        assert job.title == "Senior Automation Engineer"
        assert job.company_name == "Bosch"
        assert job.job_url == "https://bosch.successfactors.com/apply/777"

    def test_remote_detection_in_location_or_title(self):
        """
        Verifies remote detection when remote keyword is present in title or location.
        """
        scraper = SuccessFactors()
        raw_items = [
            {
                "jobReqId": "remote_sf_1",
                "jobTitle": "Remote Python Developer",
                "city": "Anywhere",
                "country": "Remote",
            }
        ]

        mock_response = MagicMock()
        mock_response.status_code = 200
        mock_response.json.return_value = make_odata_payload(raw_items)

        with patch.object(scraper.session, "get", return_value=mock_response):
            result = scraper.scrape(make_scraper_input(company_slug="sap"))

        assert len(result.jobs) == 1
        assert result.jobs[0].is_remote is True

    def test_empty_search_term_returns_empty(self):
        """
        Verifies that an empty company slug produces an empty JobResponse.
        """
        scraper = SuccessFactors()
        result = scraper.scrape(make_scraper_input(company_slug=""))
        assert result.jobs == []

    def test_both_endpoints_fail_returns_empty(self):
        """
        Verifies that when both OData and Career API fail, an empty JobResponse is returned.
        """
        scraper = SuccessFactors()
        failure_response = MagicMock()
        failure_response.status_code = 500

        with patch.object(scraper.session, "get", return_value=failure_response):
            result = scraper.scrape(make_scraper_input(company_slug="nonexistent_corp"))

        assert result.jobs == []
