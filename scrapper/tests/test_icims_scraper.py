"""
Unit tests for the iCIMS ATS XML scraper.

Validates XML feed parsing, multiple candidate XML tag lookups, date formatting,
remote role detection, location filtering, and HTTP error resilience.
"""

from __future__ import annotations

from datetime import date
from unittest.mock import MagicMock, patch

import pytest

from jobspy.icims import (
    ICIMS,
    ICIMS_XML_FEED_URL_TEMPLATE,
    ICIMS_JOB_DETAIL_URL_TEMPLATE,
)
from jobspy.model import ScraperInput, Site


def make_scraper_input(
    company_slug: str = "uber",
    location: str = "",
    is_remote: bool = False,
    results_wanted: int = 10,
) -> ScraperInput:
    """
    Constructs a ScraperInput for testing the iCIMS scraper.
    """
    input_instance = ScraperInput(
        site_type=[Site.ICIMS],
        search_term=company_slug,
        location=location,
        results_wanted=results_wanted,
        country_indeed="USA",
    )
    setattr(input_instance, "is_remote", is_remote)
    return input_instance


def make_sample_xml_feed(jobs: list[dict]) -> str:
    """
    Builds an XML string containing job elements formatted as typical iCIMS feeds.
    """
    entries = []
    for job in jobs:
        entries.append(
            f"""
            <job>
                <id>{job.get('id', '101')}</id>
                <title>{job.get('title', 'Senior Engineer')}</title>
                <city>{job.get('city', 'San Francisco')}</city>
                <state>{job.get('state', 'CA')}</state>
                <country>{job.get('country', 'United States')}</country>
                <link>{job.get('link', '')}</link>
                <posteddate>{job.get('posteddate', '2025-10-12')}</posteddate>
                <positiontype>{job.get('positiontype', 'Regular Full-Time')}</positiontype>
                <description>{job.get('description', 'Design high throughput systems.')}</description>
            </job>
            """
        )
    return f"<jobs>{''.join(entries)}</jobs>"


class TestICIMSScraper:
    """
    Test suite verifying XML parsing and job extraction for iCIMS boards.
    """

    def test_single_job_parsed_successfully(self):
        """
        Verifies standard XML entry parsing into a JobPost.
        """
        scraper = ICIMS()
        xml_payload = make_sample_xml_feed([
            {
                "id": "job_999",
                "title": "Software Engineer II",
                "city": "Bengaluru",
                "state": "Karnataka",
                "country": "India",
                "posteddate": "2025-08-20",
                "link": "https://uber.icims.com/jobs/job_999/job",
            }
        ])

        mock_response = MagicMock()
        mock_response.status_code = 200
        mock_response.text = xml_payload

        with patch.object(scraper.session, "get", return_value=mock_response):
            result = scraper.scrape(make_scraper_input(company_slug="uber"))

        assert len(result.jobs) == 1
        job = result.jobs[0]
        assert job.id == "job_999"
        assert job.title == "Software Engineer II"
        assert job.company_name == "Uber"
        assert job.job_url == "https://uber.icims.com/jobs/job_999/job"
        assert job.date_posted == date(2025, 8, 20)
        assert "Bengaluru, Karnataka, India" in str(job.location)

    def test_remote_detection_from_position_type_or_location(self):
        """
        Verifies that remote indicators within location or position type mark is_remote.
        """
        scraper = ICIMS()
        xml_payload = make_sample_xml_feed([
            {
                "id": "remote_1",
                "title": "Distributed Systems Engineer",
                "city": "Remote",
                "state": "US",
                "country": "United States",
                "positiontype": "Remote Full-Time",
            }
        ])

        mock_response = MagicMock()
        mock_response.status_code = 200
        mock_response.text = xml_payload

        with patch.object(scraper.session, "get", return_value=mock_response):
            result = scraper.scrape(make_scraper_input(company_slug="cisco"))

        assert len(result.jobs) == 1
        assert result.jobs[0].is_remote is True

    def test_fallback_url_generation_when_link_missing(self):
        """
        Verifies default URL generation template is applied when link element is absent.
        """
        scraper = ICIMS()
        xml_payload = make_sample_xml_feed([
            {
                "id": "job_555",
                "title": "Data Analyst",
                "link": "",
            }
        ])

        mock_response = MagicMock()
        mock_response.status_code = 200
        mock_response.text = xml_payload

        with patch.object(scraper.session, "get", return_value=mock_response):
            result = scraper.scrape(make_scraper_input(company_slug="snap"))

        assert len(result.jobs) == 1
        assert result.jobs[0].job_url == ICIMS_JOB_DETAIL_URL_TEMPLATE.format(
            company="snap", job_id="job_555"
        )

    def test_location_filtering_filters_non_matching(self):
        """
        Verifies that location filter excludes non-matching regions.
        """
        scraper = ICIMS()
        xml_payload = make_sample_xml_feed([
            {"id": "loc_1", "title": "Dev 1", "city": "London", "country": "UK"},
            {"id": "loc_2", "title": "Dev 2", "city": "Bengaluru", "country": "India"},
        ])

        mock_response = MagicMock()
        mock_response.status_code = 200
        mock_response.text = xml_payload

        with patch.object(scraper.session, "get", return_value=mock_response):
            result = scraper.scrape(make_scraper_input(company_slug="intel", location="india"))

        assert len(result.jobs) == 1
        assert result.jobs[0].id == "loc_2"

    def test_empty_search_term_returns_empty(self):
        """
        Verifies that empty company slug returns an empty list immediately.
        """
        scraper = ICIMS()
        result = scraper.scrape(make_scraper_input(company_slug=""))
        assert result.jobs == []

    def test_http_404_handled_gracefully(self):
        """
        Verifies HTTP 404 does not crash and returns empty jobs.
        """
        scraper = ICIMS()
        mock_response = MagicMock()
        mock_response.status_code = 404

        with patch.object(scraper.session, "get", return_value=mock_response):
            result = scraper.scrape(make_scraper_input(company_slug="nonexistent_board"))

        assert result.jobs == []

    def test_malformed_xml_handled_gracefully(self):
        """
        Verifies malformed XML string does not cause unhandled exceptions.
        """
        scraper = ICIMS()
        mock_response = MagicMock()
        mock_response.status_code = 200
        mock_response.text = "<jobs><job><title>Unclosed Tag</jobs>"

        with patch.object(scraper.session, "get", return_value=mock_response):
            result = scraper.scrape(make_scraper_input(company_slug="nvidia"))

        assert result.jobs == []
