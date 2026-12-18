"""
Unit tests for the Microsoft Careers Eightfold PCSX scraper.

Validates JSON search parsing, detail hydration, pagination, date extraction,
remote detection, location resolution, and graceful handling of HTTP errors.
"""

from __future__ import annotations

from datetime import date
from unittest.mock import MagicMock, patch

from jobspy.microsoft import (
    Microsoft,
    MICROSOFT_PCSX_SEARCH_URL,
    MICROSOFT_PCSX_DETAIL_URL,
    MICROSOFT_JOB_DETAIL_URL_TEMPLATE,
)
from jobspy.model import ScraperInput, Site


def make_scraper_input(
    search_term: str = "software",
    location: str | None = "india",
    results_wanted: int = 5,
    is_remote: bool = False,
) -> ScraperInput:
    return ScraperInput(
        site_type=[Site.MICROSOFT],
        search_term=search_term,
        location=location,
        results_wanted=results_wanted,
        is_remote=is_remote,
        country_indeed="India",
    )


def make_raw_position(
    job_id: str = "1970393556994919",
    title: str = "Software Engineer II",
    locations: list[str] | None = None,
    work_location_option: str = "onsite",
    posted_ts: int = 1767225600,
) -> dict:
    return {
        "id": int(job_id) if job_id.isdigit() else job_id,
        "name": title,
        "locations": locations if locations is not None else ["India, Telangana, Hyderabad"],
        "postedTs": posted_ts,
        "workLocationOption": work_location_option,
        "positionUrl": f"/careers/job/{job_id}",
    }


def make_search_response(positions: list[dict], status_code: int = 200) -> MagicMock:
    mock_response = MagicMock()
    mock_response.status_code = status_code
    mock_response.json.return_value = {
        "status": status_code,
        "data": {"positions": positions},
    }
    return mock_response


def make_detail_response(
    description: str = "<p>Build great things.</p>",
    job_id: str = "1970393556994919",
    status_code: int = 200,
) -> MagicMock:
    mock_response = MagicMock()
    mock_response.status_code = status_code
    mock_response.json.return_value = {
        "status": status_code,
        "data": {
            "jobDescription": description,
            "publicUrl": MICROSOFT_JOB_DETAIL_URL_TEMPLATE.format(job_id=job_id),
        },
    }
    return mock_response


class TestMicrosoftScraper:
    def test_single_page_result_parsed_correctly(self):
        scraper = Microsoft()
        raw_pos = make_raw_position()

        with patch.object(
            scraper.session,
            "get",
            side_effect=[make_search_response([raw_pos]), make_detail_response()],
        ) as mock_get:
            result = scraper.scrape(make_scraper_input(results_wanted=1))

        assert len(result.jobs) == 1
        job = result.jobs[0]
        assert job.id == "1970393556994919"
        assert job.title == "Software Engineer II"
        assert job.company_name == "Microsoft"
        assert job.job_url == MICROSOFT_JOB_DETAIL_URL_TEMPLATE.format(job_id="1970393556994919")
        assert "Build great things." in job.description
        assert mock_get.call_args_list[0].args[0] == MICROSOFT_PCSX_SEARCH_URL
        assert mock_get.call_args_list[1].args[0] == MICROSOFT_PCSX_DETAIL_URL

    def test_date_parsed_from_posted_ts(self):
        scraper = Microsoft()
        raw_pos = make_raw_position(posted_ts=1767225600)

        with patch.object(
            scraper.session,
            "get",
            side_effect=[make_search_response([raw_pos]), make_detail_response()],
        ):
            result = scraper.scrape(make_scraper_input(results_wanted=1))

        assert result.jobs[0].date_posted == date.fromtimestamp(1767225600)

    def test_remote_job_detected_from_work_location_option(self):
        scraper = Microsoft()
        raw_pos = make_raw_position(locations=["United States"], work_location_option="remote")

        with patch.object(
            scraper.session,
            "get",
            side_effect=[make_search_response([raw_pos]), make_detail_response()],
        ):
            result = scraper.scrape(make_scraper_input(location=None, is_remote=True, results_wanted=1))

        assert result.jobs[0].is_remote is True

    def test_remote_job_detected_from_title(self):
        scraper = Microsoft()
        raw_pos = make_raw_position(title="Remote Software Engineer", locations=["India"])

        with patch.object(
            scraper.session,
            "get",
            side_effect=[make_search_response([raw_pos]), make_detail_response()],
        ):
            result = scraper.scrape(make_scraper_input(results_wanted=1))

        assert result.jobs[0].is_remote is True

    def test_pagination_collects_across_pages(self):
        scraper = Microsoft()
        page_one = [make_raw_position(job_id=str(1000 + i)) for i in range(10)]
        page_two = [make_raw_position(job_id=str(2000 + i)) for i in range(5)]
        detail_responses = [make_detail_response(job_id=str(1000 + i)) for i in range(10)] + [
            make_detail_response(job_id=str(2000 + i)) for i in range(5)
        ]

        def fake_get(url, **kwargs):
            if url == MICROSOFT_PCSX_SEARCH_URL:
                start = int(kwargs["params"]["start"])
                if start == 0:
                    return make_search_response(page_one)
                if start == 10:
                    return make_search_response(page_two)
                return make_search_response([])
            return detail_responses.pop(0)

        with patch.object(scraper.session, "get", side_effect=fake_get):
            result = scraper.scrape(make_scraper_input(results_wanted=15))

        assert len(result.jobs) == 15

    def test_deduplication_across_pages(self):
        scraper = Microsoft()
        duplicate_pos = make_raw_position(job_id="999")

        with patch.object(
            scraper.session,
            "get",
            side_effect=[
                make_search_response([duplicate_pos]),
                make_detail_response(job_id="999"),
                make_search_response([duplicate_pos]),
                make_search_response([]),
            ],
        ):
            result = scraper.scrape(make_scraper_input(results_wanted=5))

        ids = [j.id for j in result.jobs]
        assert ids.count("999") == 1

    def test_http_error_returns_empty(self):
        scraper = Microsoft()

        with patch.object(scraper.session, "get", return_value=make_search_response([], status_code=403)):
            result = scraper.scrape(make_scraper_input())

        assert result.jobs == []

    def test_network_exception_returns_empty(self):
        scraper = Microsoft()

        with patch.object(scraper.session, "get", side_effect=ConnectionError("timeout")):
            result = scraper.scrape(make_scraper_input())

        assert result.jobs == []

    def test_detail_error_falls_back_cleanly(self):
        scraper = Microsoft()
        raw_pos = make_raw_position(job_id="42", title="Cloud Engineer")

        with patch.object(
            scraper.session,
            "get",
            side_effect=[
                make_search_response([raw_pos]),
                make_detail_response(status_code=500),
            ],
        ):
            result = scraper.scrape(make_scraper_input(results_wanted=1))

        assert len(result.jobs) == 1
        assert result.jobs[0].id == "42"
        assert result.jobs[0].title == "Cloud Engineer"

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
        bad_job = {"name": "No ID Job"}
        good_job = make_raw_position(job_id="42")

        with patch.object(
            scraper.session,
            "get",
            side_effect=[
                make_search_response([bad_job, good_job]),
                make_detail_response(job_id="42"),
                make_search_response([]),
            ],
        ):
            result = scraper.scrape(make_scraper_input(results_wanted=5))

        assert len(result.jobs) == 1
        assert result.jobs[0].id == "42"

    def test_results_capped_at_results_wanted(self):
        scraper = Microsoft()
        page_one = [make_raw_position(job_id=str(i)) for i in range(10)]
        side_effects = [make_search_response(page_one)] + [
            make_detail_response(job_id=str(i)) for i in range(3)
        ]

        with patch.object(scraper.session, "get", side_effect=side_effects):
            result = scraper.scrape(make_scraper_input(results_wanted=3))

        assert len(result.jobs) == 3
