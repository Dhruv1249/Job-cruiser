"""
Unified scraper orchestrator running ATS company boards, job board sources, and automated career page ATS discovery.
"""

from __future__ import annotations

import json
import logging
import math
import os
import random
import re
import sys
import threading
import time
from pathlib import Path
from concurrent.futures import ThreadPoolExecutor, as_completed

import requests
from bs4 import BeautifulSoup
from config import (
    DATA_DIR,
    MAX_WORKERS,
    REQUEST_TIMEOUT,
    BACKEND_API_URL,
    INGEST_API_KEY,
    USER_AGENT,
    PROXIES,
    WORKDAY_MAX_CONCURRENCY,
    WORKDAY_BOARD_TIMEOUT_SECONDS,
    WORKDAY_REQUEST_TIMEOUT_SECONDS,
    WORKDAY_DETAIL_TIMEOUT_SECONDS,
    WORKDAY_RETRY_TOTAL,
    WORKDAY_RETRY_DELAY_SECONDS,
    WORKDAY_RETRY_BACKOFF_MAX_SECONDS,
    WORKDAY_PACE_DELAY_SECONDS,
    WORKDAY_RESULTS_WANTED,
)

from jobspy import scrape_jobs
from jobspy.model import DescriptionFormat, Site
from jobspy.oracle_cloud import OracleCloud
from jobspy.workday import Workday
from jobspy.model import ScraperInput

IS_VERBOSE = (
    "--verbose" in sys.argv
    or "-v" in sys.argv
    or os.environ.get("VERBOSE", "").lower() in ("1", "true", "yes")
)

logger = logging.getLogger("scraper")
logger.setLevel(logging.DEBUG if IS_VERBOSE else logging.INFO)
handler = logging.StreamHandler()
handler.setFormatter(logging.Formatter("%(asctime)s IST [%(levelname)s] %(message)s", datefmt="%Y-%m-%d %H:%M:%S"))
logger.addHandler(handler)

STREAM_INGEST_LOCK = threading.Lock()
SEEN_STREAM_KEYS: set = set()
STREAM_AGGREGATED_JOBS: list[dict] = []
TOTAL_STREAM_JOBS_ADDED = 0
KNOWN_ATS_LOCK = threading.Lock()
KNOWN_ATS_CACHE: set[tuple[str, str]] = set()


def stream_ingest_jobs(new_jobs: list[dict], run_id: str | None) -> int:
    """
    Thread-safely deduplicates new jobs, registers discovered ATS slugs,
    and immediately pushes them to the backend /scraper/ingest-raw endpoint.
    """
    global TOTAL_STREAM_JOBS_ADDED
    if not new_jobs or not run_id:
        return 0

    unique_batch = []
    with STREAM_INGEST_LOCK:
        for job_record in new_jobs:
            dedup_key = (
                (job_record.get("company") or "").strip().lower(),
                (job_record.get("title") or "").strip().lower(),
                (job_record.get("location") or "").strip().lower(),
            )
            if dedup_key not in SEEN_STREAM_KEYS:
                SEEN_STREAM_KEYS.add(dedup_key)
                unique_batch.append(job_record)
                STREAM_AGGREGATED_JOBS.append(job_record)

    if not unique_batch:
        return 0

    for job_record in unique_batch:
        candidate_pairs: list[tuple[str, str]] = []
        job_url = job_record.get("absolute_url") or ""
        discovered_ats = extract_ats_slug(job_url)
        if discovered_ats:
            candidate_pairs.append(discovered_ats)
        raw_desc = job_record.get("raw_description") or ""
        if raw_desc:
            candidate_pairs.extend(extract_ats_slugs_from_text(raw_desc))
        for ats_platform, ats_slug in candidate_pairs:
            register_discovered_ats_slug(ats_platform, ats_slug)

    ingest_request_headers = {
        "X-Ingest-Key": INGEST_API_KEY,
        "Content-Type": "application/json",
    }
    ingest_endpoint_url = f"{BACKEND_API_URL}/scraper/ingest-raw"

    try:
        response = requests.post(
            ingest_endpoint_url,
            json={"run_id": run_id, "jobs": unique_batch},
            headers=ingest_request_headers,
            timeout=30,
        )
        if response.status_code == 200:
            added = response.json().get("jobs_added", 0)
            with STREAM_INGEST_LOCK:
                TOTAL_STREAM_JOBS_ADDED += added
            source_tag = unique_batch[0].get("source", "unknown") if unique_batch else "unknown"
            logger.info(f"[ingest] Streamed {len(unique_batch)} jobs → {added} new to DB ({source_tag})")
            return added
        else:
            logger.warning(f"[ingest] Stream batch returned HTTP {response.status_code}: {response.text[:200]}")
    except Exception as stream_err:
        logger.error(f"[ingest] Stream batch failed: {type(stream_err).__name__}: {stream_err}")

    return 0


def retry_with_backoff(func, max_attempts, backoff_seconds, label):
    """
    Executes a function with retries and exponential backoff.
    """
    attempt = 1
    while attempt <= max_attempts:
        try:
            return func()
        except Exception as e:
            if attempt == max_attempts:
                raise e
            logger.warning(f"{label} Failed (attempt {attempt}/{max_attempts}): {type(e).__name__}: {str(e)}")
            time.sleep(backoff_seconds)
            attempt += 1


DEFAULT_KEYWORDS = [
    "software engineer",
    "software developer",
    "sde i",
    "backend engineer",
    "backend developer",
    "full stack engineer",
    "full stack developer",
    "frontend engineer",
    "product engineer",
    "founding engineer",
    "founding backend engineer",
    "distributed systems engineer",
    "microservices engineer",
    "new grad software engineer",
    "graduate software engineer",
    "junior software engineer",
    "junior backend engineer",
    "software engineer intern",
    "backend intern",
    "devops intern",
    "sre intern",
    "golang developer",
    "golang engineer",
    "rust developer",
    "rust engineer",
    "c++ engineer",
    "systems engineer",
    "embedded software engineer",
    "firmware engineer",
    "linux kernel developer",
    "operating systems engineer",
    "low level software engineer",
    "python developer",
    "python backend engineer",
    "node.js developer",
    "typescript developer",
    "react developer",
    "next.js developer",
    "fastapi developer",
    "flutter developer",
    "android developer",
    "mobile engineer",
    "cloud engineer",
    "devops engineer",
    "site reliability engineer",
    "platform engineer",
    "infrastructure engineer",
    "kubernetes engineer",
    "aws engineer",
    "gcp engineer",
    "ai engineer",
    "genai engineer",
    "llm engineer",
    "applied ai engineer",
    "machine learning engineer",
    "mlops engineer",
    "data engineer",
    "data platform engineer",
    "solutions engineer",
    "forward deployed engineer",
]

CITY_SPLIT_INDIA_KEYWORDS = [
    "software engineer",
    "backend engineer",
    "full stack engineer",
    "devops engineer",
    "data engineer",
]

INDIA_HUB_CITIES = [
    "Bengaluru",
    "Hyderabad",
    "Pune",
    "Gurugram",
]


def fetch_master_keywords() -> list[str]:
    """
    Fetches the latest approved master search keywords from the backend API.
    """
    try:
        response = requests.get(f"{BACKEND_API_URL}/keywords", timeout=10)
        if response.status_code == 200:
            received_keywords = response.json().get("data", [])
            if received_keywords:
                return received_keywords
    except Exception as keyword_fetch_error:
        logger.warning(f"[orchestrator] Failed to fetch master keywords from backend: {type(keyword_fetch_error).__name__}: {keyword_fetch_error}. Using defaults.")
    return DEFAULT_KEYWORDS


KEYWORDS = fetch_master_keywords()

SINGLE_CALL_FEED_SITES = [
    Site.REMOTEOK,
    Site.WEWORKREMOTELY,
    Site.HN_HIRING,
    Site.YC_STARTUP,
    Site.HIMALAYAS,
    Site.JOBSPRESSO,
    Site.WORKING_NOMADS,
    Site.REMOTIVE,
    Site.ARBEITNOW,
    Site.JOBICY,
    Site.LANDING_JOBS,
    Site.BUILTIN,
    Site.CUTSHORT,
    Site.INSTAHYRE,
    Site.INTERNSHALA,
]

INDIA_SINGLE_CALL_SITES = frozenset({
    Site.CUTSHORT,
    Site.INSTAHYRE,
    Site.INTERNSHALA,
})

KEYWORD_SEARCHABLE_INDIA_SITES = [
    Site.INDEED,
    Site.LINKEDIN,
    Site.AMAZON,
    Site.GOOGLE_CAREERS,
    Site.MICROSOFT,
]

KEYWORD_SEARCHABLE_REMOTE_SITES = [
    Site.INDEED,
    Site.AMAZON,
    Site.GOOGLE_CAREERS,
    Site.MICROSOFT,
]

SKIPPED_ATS_PLATFORMS = frozenset({"icims", "jobvite", "ultipro"})

PROXY_REQUIRED_SITES = {
    Site.LINKEDIN,
}

LINKEDIN_QUERY_LOCK = threading.Lock()
WORKDAY_RATE_LIMIT_SEMAPHORE = threading.Semaphore(max(1, WORKDAY_MAX_CONCURRENCY))
MICROSOFT_RATE_LIMIT_SEMAPHORE = threading.Semaphore(2)

ATS_DETECTION_PATTERNS = [
    (re.compile(r"(?:boards|job-boards|boards\.eu)\.greenhouse\.io/([a-zA-Z0-9_\-\.]+)"), "greenhouse"),
    (re.compile(r"jobs\.lever\.co/([a-zA-Z0-9_\-\.]+)"), "lever"),
    (re.compile(r"jobs\.ashbyhq\.com/([a-zA-Z0-9_\-\.]+)"), "ashby"),
    (re.compile(r"jobs\.smartrecruiters\.com/([a-zA-Z0-9_\-\.]+)"), "smartrecruiters"),
    (re.compile(r"([a-z0-9-]+)\.wd\d+\.myworkday(?:site|jobs)\.com"), "workday"),
    (re.compile(r"apply\.workable\.com/([a-zA-Z0-9_\-\.]+)"), "workable"),
    (re.compile(r"ats\.rippling\.com/([a-zA-Z0-9_\-\.]+)"), "rippling"),
    (re.compile(r"([a-z0-9-]+)\.breezy\.hr"), "breezy"),
    (re.compile(r"([a-z0-9-]+(?:\.fa(?:\.[a-z0-9-]+)?))\.oraclecloud\.com"), "oracle_cloud"),
    (re.compile(r"([a-z0-9-]+)\.icims\.com"), "icims"),
    (re.compile(r"([a-z0-9-]+)\.successfactors\.(?:com|eu)/careers"), "successfactors"),
    (re.compile(r"[/?]jv/([a-zA-Z0-9_\-]+)(?:/|$)", re.IGNORECASE), "jobvite"),
    (re.compile(r"recruiting\.ultipro\.com/([a-zA-Z0-9_\-]+)"), "ultipro"),
]

WORKDAY_JUNK_TENANTS = frozenset({"wd1", "wd3", "wd5", "wd12", "workday", "myworkdayjobs", "myworkdaysite", "www"})
ICIMS_JUNK_SUBDOMAINS = frozenset({"www", "cookie-policy-scripts", "login", "static"})
SUCCESSFACTORS_HOST_REGEX = re.compile(r"^career\d+$")
WORKDAY_LOCALE_SEGMENT_REGEX = re.compile(r"^[a-z]{2}(?:-[a-z]{2})?$")
BREEZY_JUNK_SUBDOMAINS = frozenset({"app", "www", "breezy", "cdn", "static"})
ATS_TEXT_URL_REGEX = re.compile(r"https?://[^\s\"'<>()\[\]]+")

VALID_ATS_SLUG_REGEX = re.compile(r"^[a-zA-Z0-9][a-zA-Z0-9_\-\.]{0,98}[a-zA-Z0-9]$|^[a-zA-Z0-9]$")


def is_valid_ats_slug(slug_candidate: str) -> bool:
    """
    Validates that candidate ATS slug contains only allowable alphanumeric and separator characters.
    """
    if not slug_candidate or len(slug_candidate) > 100:
        return False
    return bool(VALID_ATS_SLUG_REGEX.match(slug_candidate))


CAREER_PATH_PATTERNS = ["/jobs", "/careers", "/career", "/work-with-us", "/join-us", "/openings"]
CAREER_SUBDOMAIN_PATTERNS = ["careers", "jobs"]

HTTP_PROBE_SESSION = requests.Session()
HTTP_PROBE_SESSION.headers.update(
    {
        "User-Agent": "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36",
        "Accept": "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
    }
)
HTTP_PROBE_SESSION.max_redirects = 5


def fetch_ats_slugs() -> dict[str, list[str]]:
    """
    Fetches active ATS platform and slug configurations from the backend API.
    """
    request_headers = {
        "X-Ingest-Key": INGEST_API_KEY,
    }
    url = f"{BACKEND_API_URL}/scraper/ats-slugs"
    logger.debug(f"[ats-slugs] Fetching from {url}")
    try:
        response = requests.get(url, headers=request_headers, timeout=15)
        if response.status_code == 200:
            data = response.json().get("data", {})
            slugs_str = ", ".join(f"{k}={len(v)}" for k, v in data.items())
            logger.info(f"[ats-slugs] Fetched: {slugs_str}")
            return data
    except Exception as e:
        logger.error(f"[ats-slugs] Failed to fetch ats slugs: {e}")
    return {}


def is_junk_ats_slug(platform_name: str, company_slug: str) -> bool:
    """
    Returns True when an ATS platform and slug pair represents a generic infrastructure host rather than a company.
    """
    normalized_platform = (platform_name or "").strip().lower()
    normalized_slug = (company_slug or "").strip().lower()
    if normalized_platform == "successfactors" and SUCCESSFACTORS_HOST_REGEX.match(normalized_slug):
        return True
    if normalized_platform == "workday" and normalized_slug in WORKDAY_JUNK_TENANTS:
        return True
    if normalized_platform == "icims" and (
        normalized_slug in ICIMS_JUNK_SUBDOMAINS or normalized_slug.startswith("internal")
    ):
        return True
    if normalized_platform == "greenhouse" and normalized_slug in ("embed", "jobs", "api"):
        return True
    if normalized_platform == "breezy" and normalized_slug in BREEZY_JUNK_SUBDOMAINS:
        return True
    return False


def register_discovered_ats_slug(platform_name: str, company_slug: str) -> None:
    """
    Registers a newly discovered ATS company slug with the backend API, deduplicating within the current run.
    """
    normalized_platform = (platform_name or "").strip().lower()
    normalized_slug = (company_slug or "").strip().lower()
    if (
        not normalized_platform
        or not normalized_slug
        or not is_valid_ats_slug(normalized_slug)
        or is_junk_ats_slug(normalized_platform, normalized_slug)
    ):
        return
    cache_key = (normalized_platform, normalized_slug)
    with KNOWN_ATS_LOCK:
        if cache_key in KNOWN_ATS_CACHE:
            return
        KNOWN_ATS_CACHE.add(cache_key)
    request_headers = {
        "X-Ingest-Key": INGEST_API_KEY,
        "Content-Type": "application/json",
    }
    request_payload = {
        "platform": normalized_platform,
        "slug": normalized_slug,
    }
    try:
        requests.post(
            f"{BACKEND_API_URL}/scraper/register-ats-slug",
            json=request_payload,
            headers=request_headers,
            timeout=10,
        )
    except Exception as e:
        logger.error(f"[ats-discovery] Error registering discovered slug {normalized_platform} {normalized_slug}: {e}")


def generate_career_page_candidates(company_name: str, company_domain: str = "") -> list[str]:
    """
    Generates candidate career URLs from a company name and optional verified domain.
    """
    candidates = []

    if company_domain:
        cleaned_domain = company_domain.strip().lower().replace("http://", "").replace("https://", "").rstrip("/")
        if cleaned_domain:
            for path in CAREER_PATH_PATTERNS:
                candidates.append(f"https://{cleaned_domain}{path}")
            for subdomain in CAREER_SUBDOMAIN_PATTERNS:
                candidates.append(f"https://{subdomain}.{cleaned_domain}")

    sanitized = re.sub(
        r"\b(inc\.?|llc\.?|ltd\.?|corp\.?|co\.?|plc\.?|technologies|solutions|services|group)\b",
        "",
        company_name,
        flags=re.IGNORECASE,
    )
    url_slug = re.sub(r"[^a-z0-9]", "", sanitized.lower().strip())
    if url_slug and len(url_slug) >= 3:
        for path in CAREER_PATH_PATTERNS:
            candidates.append(f"https://{url_slug}.com{path}")
        for subdomain in CAREER_SUBDOMAIN_PATTERNS:
            candidates.append(f"https://{subdomain}.{url_slug}.com")

    seen = set()
    unique_candidates = []
    for candidate in candidates:
        if candidate not in seen:
            seen.add(candidate)
            unique_candidates.append(candidate)

    return unique_candidates


def probe_single_career_page(company_name: str, company_domain: str = "") -> tuple[str, str, str] | None:
    """
    Probes candidate URLs for a company and extracts ATS configuration details if matched.
    """
    for candidate_url in generate_career_page_candidates(company_name, company_domain):
        try:
            response = HTTP_PROBE_SESSION.get(candidate_url, timeout=8, allow_redirects=True)
            for pattern, platform_name in ATS_DETECTION_PATTERNS:
                url_match = pattern.search(response.url)
                if url_match:
                    extracted = extract_ats_slug(response.url)
                    if extracted:
                        return extracted[0], extracted[1], response.url
                    slug_candidate = url_match.group(1).lower().strip("/")
                    if is_valid_ats_slug(slug_candidate) and not is_junk_ats_slug(platform_name, slug_candidate):
                        return platform_name, slug_candidate, response.url
                if response.status_code == 200:
                    text_extracted = extract_ats_slugs_from_text(response.text)
                    if text_extracted:
                        return text_extracted[0][0], text_extracted[0][1], response.url
                    text_match = pattern.search(response.text)
                    if text_match:
                        slug_candidate = text_match.group(1).lower().strip("/")
                        if is_valid_ats_slug(slug_candidate) and not is_junk_ats_slug(platform_name, slug_candidate):
                            return platform_name, slug_candidate, response.url
        except Exception as probe_error:
            logger.debug(f"[ats-discovery] Probe failed for {candidate_url}: {type(probe_error).__name__}: {probe_error}")
            continue
    return None



def probe_unmapped_companies(concurrency: int = 20, max_probes_per_run: int = 10000) -> int:
    """
    Probes a batch of unmapped companies from the backend and registers newly found ATS integrations.
    """
    request_headers = {
        "X-Ingest-Key": INGEST_API_KEY,
    }
    try:
        api_response = requests.get(
            f"{BACKEND_API_URL}/scraper/companies?limit={max_probes_per_run}",
            headers=request_headers,
            timeout=30,
        )
        if api_response.status_code != 200:
            return 0
        raw_company_data = api_response.json().get("data", [])
    except Exception as e:
        logger.error(f"[ats-discovery] Failed to fetch unmapped companies: {e}")
        return 0

    probed_batch = raw_company_data[:max_probes_per_run]
    discovered_count = 0

    with ThreadPoolExecutor(max_workers=concurrency) as probe_executor:
        future_map = {}
        for target in probed_batch:
            if isinstance(target, dict):
                company_name = target.get("name", "")
                company_domain = target.get("domain", "")
            else:
                company_name = str(target)
                company_domain = ""

            if company_name:
                future = probe_executor.submit(probe_single_career_page, company_name, company_domain)
                future_map[future] = company_name

        for future in as_completed(future_map):
            try:
                result = future.result()
                if result:
                    platform_name, company_slug, url = result
                    logger.info(f"[ats-discovery] Found new {platform_name} slug: {company_slug} at {url}")
                    register_discovered_ats_slug(platform_name, company_slug)
                    discovered_count += 1
            except Exception as e:
                logger.error(f"[ats-discovery] Probe failed: {e}")

    return discovered_count


def start_run() -> str | None:
    """
    Registers a new scraper run with the backend telemetry system.
    """
    request_headers = {
        "X-Ingest-Key": INGEST_API_KEY,
        "Content-Type": "application/json",
    }
    try:
        target_endpoint = f"{BACKEND_API_URL}/scraper/start"
        response = requests.post(target_endpoint, headers=request_headers, timeout=20)
        if response.status_code == 200:
            run_id = response.json().get("run_id")
            logger.info(f"[orchestrator] Started run {run_id}")
            return run_id
    except Exception as e:
        logger.error(f"[orchestrator] Failed to start run: {e}")
    return None



def finish_run(run_id: str, run_status: str, error_message: str | None = None, source_statistics: dict | None = None, total_jobs: int = 0) -> None:
    """
    Notifies the backend telemetry system that the scraper run has concluded.
    """
    request_headers = {
        "X-Ingest-Key": INGEST_API_KEY,
        "Content-Type": "application/json",
    }
    request_payload = {
        "run_id": run_id,
        "status": run_status,
        "error_message": error_message,
        "sources_hit": source_statistics or {},
    }
    logger.info(f"[orchestrator] Run {run_id} finished with status={run_status}, jobs_added={total_jobs}")
    try:
        target_endpoint = f"{BACKEND_API_URL}/scraper/finish"
        requests.post(target_endpoint, json=request_payload, headers=request_headers, timeout=20)
    except Exception as e:
        logger.error(f"[orchestrator] Failed to finish run {run_id}: {e}")


def save_json(data_payload, target_file_path: Path) -> None:
    """
    Serializes data to a local JSON file without whitespace indentation for high throughput.
    """
    with open(target_file_path, "w", encoding="utf-8") as file_stream:
        json.dump(data_payload, file_stream, ensure_ascii=False)


def ensure_dir(directory_path: Path) -> None:
    """
    Ensures that the specified directory exists on the filesystem.
    """
    directory_path.mkdir(parents=True, exist_ok=True)


def sanitize_company_name(raw_company_name) -> str:
    """
    Sanitizes raw company names into safe strings suitable for indexing.
    """
    if not raw_company_name or not isinstance(raw_company_name, (str, bytes)):
        return "Unknown"

    company_string = str(raw_company_name).strip()
    if not company_string or company_string.lower() == "nan":
        return "Unknown"

    parsed_html_text = BeautifulSoup(company_string, "html.parser").get_text()
    if "http://" in parsed_html_text or "https://" in parsed_html_text:
        parsed_html_text = parsed_html_text.split("http")[0].strip()

    for invalid_character in ["/", "\\", ":", "*", "?", '"', "<", ">", "|"]:
        parsed_html_text = parsed_html_text.replace(invalid_character, " ")

    cleaned_company_name = parsed_html_text.strip()[:50].strip()
    return cleaned_company_name if cleaned_company_name else "Unknown"


def extract_ats_slug(job_url: str) -> tuple[str, str] | None:
    """
    Extracts ATS platform name and company slug from a job posting URL.
    """
    if not job_url:
        return None


    normalized_url = job_url.lower()

    if "boards.greenhouse.io/" in normalized_url or "boards-api.greenhouse.io/" in normalized_url:
        for_match = re.search(r"[?&]for=([a-zA-Z0-9_\-]+)", job_url)
        url_components = [component for component in job_url.split("/") if component]
        for index, component in enumerate(url_components):
            if "greenhouse.io" in component and index + 1 < len(url_components):
                slug = url_components[index + 1].split("?")[0].split("#")[0].strip().lower()
                if slug == "embed":
                    if for_match:
                        for_slug = for_match.group(1).strip().lower()
                        if is_valid_ats_slug(for_slug) and not is_junk_ats_slug("greenhouse", for_slug):
                            return "greenhouse", for_slug
                    break
                if is_valid_ats_slug(slug) and not is_junk_ats_slug("greenhouse", slug):
                    return "greenhouse", slug

    if "jobs.lever.co/" in normalized_url:
        url_components = [component for component in job_url.split("/") if component]
        for index, component in enumerate(url_components):
            if "lever.co" in component and index + 1 < len(url_components):
                slug = url_components[index + 1].split("?")[0].split("#")[0].strip().lower()
                if is_valid_ats_slug(slug):
                    return "lever", slug

    if "jobs.ashbyhq.com/" in normalized_url:
        url_components = [component for component in job_url.split("/") if component]
        for index, component in enumerate(url_components):
            if "ashbyhq.com" in component and index + 1 < len(url_components):
                slug = url_components[index + 1].split("?")[0].split("#")[0].strip().lower()
                if is_valid_ats_slug(slug):
                    return "ashby", slug

    if "jobs.smartrecruiters.com/" in normalized_url:
        url_components = [component for component in job_url.split("/") if component]
        for index, component in enumerate(url_components):
            if "smartrecruiters.com" in component and index + 1 < len(url_components):
                slug = url_components[index + 1].split("?")[0].split("#")[0].strip().lower()
                if is_valid_ats_slug(slug):
                    return "smartrecruiters", slug

    if "apply.workable.com/" in normalized_url:
        url_components = [component for component in job_url.split("/") if component]
        for index, component in enumerate(url_components):
            if "workable.com" in component and index + 1 < len(url_components):
                slug = url_components[index + 1].split("?")[0].split("#")[0].strip().lower()
                if slug not in ("api", "jobs", "j") and is_valid_ats_slug(slug):
                    return "workable", slug

    if "ats.rippling.com/" in normalized_url:
        url_components = [component for component in job_url.split("/") if component]
        for index, component in enumerate(url_components):
            if "rippling.com" in component and index + 1 < len(url_components):
                slug = url_components[index + 1].split("?")[0].split("#")[0].strip().lower()
                if slug not in ("api", "jobs", "www") and is_valid_ats_slug(slug):
                    return "rippling", slug

    if ".breezy.hr" in normalized_url:
        host_domain = job_url.split("://")[-1].split("/")[0]
        slug = host_domain.split(".")[0].strip().lower()
        if slug not in BREEZY_JUNK_SUBDOMAINS and is_valid_ats_slug(slug):
            return "breezy", slug

    if ".myworkdaysite.com/" in normalized_url or ".myworkdayjobs.com/" in normalized_url:
        without_scheme = job_url.split("://")[-1]
        host_domain = without_scheme.split("/")[0].lower()
        host_parts = host_domain.split(".")
        if len(host_parts) >= 4 and host_parts[1].startswith("wd") and host_parts[2] in ("myworkdayjobs", "myworkdaysite"):
            tenant = host_parts[0].strip()
            shard = host_parts[1].strip()
            domain_tag = host_parts[2].strip()
            if tenant and tenant not in WORKDAY_JUNK_TENANTS:
                path_segments = [
                    seg.split("?")[0].split("#")[0].strip().lower()
                    for seg in without_scheme.split("/")[1:]
                    if seg.split("?")[0].split("#")[0].strip()
                ]
                site_segment = ""
                for segment in path_segments:
                    if WORKDAY_LOCALE_SEGMENT_REGEX.match(segment):
                        continue
                    if segment in ("recruiting", "wday", "cxs"):
                        continue
                    if segment == tenant:
                        continue
                    if segment in ("job", "details", "jobs"):
                        break
                    site_segment = segment
                    break
                encoded_slug = f"{tenant}.{shard}.{domain_tag}.{site_segment}" if site_segment else f"{tenant}.{shard}.{domain_tag}"
                if is_valid_ats_slug(encoded_slug):
                    return "workday", encoded_slug

    if ".oraclecloud.com" in normalized_url and ".fa." in normalized_url:
        host_domain = job_url.split("://")[-1].split("/")[0].lower()
        host_prefix = host_domain.split(".oraclecloud.com")[0].strip()
        host_parts = host_prefix.split(".")
        if len(host_parts) == 2 and host_parts[1] == "fa" and is_valid_ats_slug(host_parts[0]):
            return "oracle_cloud", host_parts[0]
        if len(host_parts) >= 3 and host_parts[1] == "fa" and is_valid_ats_slug(host_prefix):
            return "oracle_cloud", host_prefix

    if ".icims.com" in normalized_url:
        host_domain = job_url.split("://")[-1].split("/")[0]
        slug = host_domain.split(".")[0].strip().lower()
        if slug not in ICIMS_JUNK_SUBDOMAINS and not slug.startswith("internal") and is_valid_ats_slug(slug):
            return "icims", slug

    if ".successfactors." in normalized_url:
        company_param_match = re.search(r"[?&]company=([a-zA-Z0-9_\-]+)", job_url)
        if company_param_match:
            slug = company_param_match.group(1).strip().lower()
            if is_valid_ats_slug(slug):
                return "successfactors", slug
        host_domain = job_url.split("://")[-1].split("/")[0]
        slug = host_domain.split(".")[0].strip().lower()
        if not SUCCESSFACTORS_HOST_REGEX.match(slug) and is_valid_ats_slug(slug):
            return "successfactors", slug

    if "jobvite.com" in normalized_url:
        jobvite_slug_match = re.search(r"[?&]jv=([a-zA-Z0-9_\-]+)", job_url)
        if jobvite_slug_match:
            slug = jobvite_slug_match.group(1).lower()
            if is_valid_ats_slug(slug):
                return "jobvite", slug
        url_components = [component for component in job_url.split("/") if component]
        for index, component in enumerate(url_components):
            if "jobvite.com" in component and index + 1 < len(url_components):
                slug = url_components[index + 1].split("?")[0].split("#")[0].strip().lower()
                if is_valid_ats_slug(slug):
                    return "jobvite", slug

    if "recruiting.ultipro.com/" in normalized_url:
        url_components = [component for component in job_url.split("/") if component]
        for index, component in enumerate(url_components):
            if "ultipro.com" in component and index + 1 < len(url_components):
                slug = url_components[index + 1].split("?")[0].split("#")[0].strip().lower()
                if is_valid_ats_slug(slug):
                    return "ultipro", slug

    return None


def extract_ats_slugs_from_text(text: str) -> list[tuple[str, str]]:
    """
    Scans free-form job description text for embedded ATS URLs and returns unique (platform, slug) pairs.
    """
    if not text:
        return []
    discovered: list[tuple[str, str]] = []
    seen: set[tuple[str, str]] = set()
    for url_candidate in ATS_TEXT_URL_REGEX.findall(text):
        cleaned_url = url_candidate.rstrip(".,;:)")
        parsed = extract_ats_slug(cleaned_url)
        if parsed and parsed not in seen:
            seen.add(parsed)
            discovered.append(parsed)
    return discovered


INDIAN_LOCATIONS = [
    "india", "bengaluru", "bangalore", "hyderabad", "pune", "mumbai", "delhi", "noida",
    "gurgaon", "gurugram", "chennai", "kolkata", "ahmedabad", "indore", "kochi", "trivandrum",
    "chandigarh", "jaipur", "coimbatore", "cochin", "thiruvananthapuram", "karnataka",
    "telangana", "maharashtra", "tamil nadu", "haryana", "uttar pradesh", "kerala",
    "west bengal", "gujarat", "punjab", "rajasthan"
]

REMOTE_INDICATORS = [
    "remote", "wfh", "work from home", "work-from-home", "global", "worldwide", "anywhere",
    "flexible", "distributed", "virtual", "telecommute", "home-based", "home based", "everywhere"
]

EXPLICIT_NON_INDIA_RESTRICTIONS = [
    "us citizenship required", "us citizen required", "us resident only", "must reside in us",
    "must reside in the us", "must reside in the united states", "must reside in uk",
    "must reside in canada", "us security clearance", "active secret clearance",
    "top secret clearance", "us time zone required", "us timezone required", "est timezone only",
    "pst timezone only", "us/canada only", "canada only", "us remote only", "u.s. remote only",
    "uk remote only", "eu remote only", "europe remote only"
]


VISA_SPONSORSHIP_INDICATORS = [
    "visa sponsorship",
    "sponsor visa",
    "relocation assistance",
    "relocation package",
    "work permit sponsorship",
]

INDIAN_STATE_CODES = frozenset({
    "ap", "ar", "as", "br", "cg", "ch", "dd", "dl", "dn", "ga", "gj", "hp", "hr",
    "jh", "jk", "ka", "kl", "la", "ld", "mh", "ml", "mn", "mp", "mz", "nl", "od",
    "or", "pb", "py", "rj", "sk", "tg", "tn", "tr", "ts", "uk", "up", "ut", "wb",
})

INDIA_WORD_REGEX = re.compile(r"\bindia\b")
INDIA_PREFIX_REGEX = re.compile(r"^(?:in|ind)(?:\s*$|\s*,)")
INDIA_COUNTRY_SUFFIX_REGEX = re.compile(r"(?:^|,\s*)ind\s*$")
INDIA_STATE_COUNTRY_REGEX = re.compile(r"^(?:[^,]+,\s*)?([a-z]{2}),\s*in\s*$")


def is_location_in_scope(
    location_string: str,
    is_remote_position: bool = False,
    description: str = "",
    india_country_hint: bool = False,
) -> bool:
    """
    Evaluates whether a job position is in scope for Indian candidates, global remote seekers,
    or roles explicitly offering international visa sponsorship.
    """
    if not location_string:
        return True

    if is_remote_position:
        return True

    normalized_location = location_string.strip().lower()

    if any(restriction in normalized_location for restriction in EXPLICIT_NON_INDIA_RESTRICTIONS):
        return False

    for indian_region in INDIAN_LOCATIONS:
        if indian_region == "india":
            if INDIA_WORD_REGEX.search(normalized_location):
                return True
        elif indian_region in normalized_location:
            return True

    if INDIA_PREFIX_REGEX.match(normalized_location) or INDIA_COUNTRY_SUFFIX_REGEX.search(normalized_location):
        return True

    state_country_match = INDIA_STATE_COUNTRY_REGEX.match(normalized_location)
    if state_country_match and state_country_match.group(1) in INDIAN_STATE_CODES:
        return True

    if india_country_hint and normalized_location.endswith(", in") and "indiana" not in normalized_location:
        return True

    if any(indicator in normalized_location for indicator in REMOTE_INDICATORS):
        return True

    if description:
        normalized_desc = description.lower()
        if any(indicator in normalized_desc for indicator in VISA_SPONSORSHIP_INDICATORS):
            return True

    return False


def sanitize_scalar(value, default=None):
    """
    Returns a JSON-safe scalar, replacing any float nan/inf (which pandas uses for missing values)
    with the specified default so json.dumps never raises ValueError.
    """
    if isinstance(value, float) and not math.isfinite(value):
        return default
    return value


def normalize_job_post(raw_job_record, source_identifier: str, company_name: str | None = None) -> dict:
    """
    Normalizes a job listing from diverse source objects into a uniform dictionary representation.
    """
    if isinstance(raw_job_record, dict):
        job_identifier = raw_job_record.get("job_id") or raw_job_record.get("id") or ""
        job_title = raw_job_record.get("title") or ""
        extracted_company = company_name or raw_job_record.get("company") or raw_job_record.get("company_name") or ""
        job_url = raw_job_record.get("absolute_url") or raw_job_record.get("job_url") or ""
        job_location = raw_job_record.get("location") or ""
        job_description = raw_job_record.get("description_text") or raw_job_record.get("description") or ""
        updated_timestamp = raw_job_record.get("updated_at") or raw_job_record.get("date_posted") or ""
        job_departments = raw_job_record.get("departments") or []
        job_offices = raw_job_record.get("offices") or []
        salary_min = raw_job_record.get("salary_min") or 0
        salary_max = raw_job_record.get("salary_max") or 0
        currency = raw_job_record.get("currency") or ""
    else:
        job_identifier = sanitize_scalar(getattr(raw_job_record, "id", "")) or sanitize_scalar(getattr(raw_job_record, "job_id", "")) or ""
        job_title = sanitize_scalar(getattr(raw_job_record, "title", ""), default="") or ""
        extracted_company = company_name or sanitize_scalar(getattr(raw_job_record, "company_name", ""), default="") or sanitize_scalar(getattr(raw_job_record, "company", ""), default="") or ""
        job_url = sanitize_scalar(getattr(raw_job_record, "job_url", ""), default="") or sanitize_scalar(getattr(raw_job_record, "absolute_url", ""), default="") or ""

        location_attribute = getattr(raw_job_record, "location", None)
        if location_attribute and hasattr(location_attribute, "display_location"):
            job_location = location_attribute.display_location()
        else:
            job_location = str(location_attribute) if location_attribute and not (isinstance(location_attribute, float) and not math.isfinite(location_attribute)) else ""

        job_description = sanitize_scalar(getattr(raw_job_record, "description", ""), default="") or sanitize_scalar(getattr(raw_job_record, "description_text", ""), default="") or ""

        date_posted_attribute = getattr(raw_job_record, "date_posted", None)
        if date_posted_attribute and not (isinstance(date_posted_attribute, float) and not math.isfinite(date_posted_attribute)):
            if hasattr(date_posted_attribute, "isoformat"):
                updated_timestamp = date_posted_attribute.isoformat() + "T00:00:00Z"
            else:
                updated_timestamp = str(date_posted_attribute)
        else:
            updated_timestamp = sanitize_scalar(getattr(raw_job_record, "updated_at", ""), default="") or ""

        job_departments = getattr(raw_job_record, "departments", []) or []
        job_offices = getattr(raw_job_record, "offices", []) or []

        raw_salary_min = sanitize_scalar(getattr(raw_job_record, "min_amount", None), default=None)
        raw_salary_max = sanitize_scalar(getattr(raw_job_record, "max_amount", None), default=None)
        try:
            salary_min = int(raw_salary_min) if raw_salary_min is not None else 0
        except (TypeError, ValueError):
            salary_min = 0
        try:
            salary_max = int(raw_salary_max) if raw_salary_max is not None else 0
        except (TypeError, ValueError):
            salary_max = 0
        currency = sanitize_scalar(getattr(raw_job_record, "currency", ""), default="") or ""

    return {
        "job_id": str(job_identifier),
        "title": job_title,
        "updated_at": updated_timestamp,
        "absolute_url": job_url,
        "location": job_location,
        "departments": job_departments if isinstance(job_departments, list) else [],
        "offices": job_offices if isinstance(job_offices, list) else [],
        "description_text": job_description,
        "company": sanitize_company_name(extracted_company),
        "source": source_identifier,
        "salary_min": salary_min,
        "salary_max": salary_max,
        "currency": currency,
    }


def deduplicate_jobs(jobs_collection: list[dict]) -> list[dict]:
    """
    Deduplicates a collection of normalized job records based on company, title, and location.
    """
    seen_identifiers = set()
    unique_job_records = []
    for job_record in jobs_collection:
        deduplication_key = (
            (job_record.get("company") or "").strip().lower(),
            (job_record.get("title") or "").strip().lower(),
            (job_record.get("location") or "").strip().lower(),
        )
        if deduplication_key not in seen_identifiers:
            seen_identifiers.add(deduplication_key)
            unique_job_records.append(job_record)
    return unique_job_records


def process_company(company_slug: str, platform_name: str, run_id: str | None = None) -> dict:
    """
    Scrapes job listings for a designated company slug on a specific ATS platform.
    """
    if platform_name.lower() in SKIPPED_ATS_PLATFORMS or is_junk_ats_slug(platform_name, company_slug):
        logger.debug(f"[{platform_name}:{company_slug}] Skipping blocked, junk, or unimplemented ATS platform")
        return {
            "company": company_slug,
            "platform": platform_name,
            "jobs": [],
            "status": "skipped",
        }

    logger.info(f"[{platform_name}:{company_slug}] Starting scrape")
    start_time = time.time()
    extracted_jobs = []
    execution_status = "failed"
    
    def do_workday_scrape():
        with WORKDAY_RATE_LIMIT_SEMAPHORE:
            workday_scraper = Workday(
                user_agent=USER_AGENT,
                request_timeout=WORKDAY_REQUEST_TIMEOUT_SECONDS,
                detail_timeout=WORKDAY_DETAIL_TIMEOUT_SECONDS,
                max_duration_seconds=WORKDAY_BOARD_TIMEOUT_SECONDS,
                respect_retry_after_header=False,
                retry_total=WORKDAY_RETRY_TOTAL,
                retry_delay=WORKDAY_RETRY_DELAY_SECONDS,
                retry_backoff_max=WORKDAY_RETRY_BACKOFF_MAX_SECONDS,
                location_filter=lambda location_text, is_remote_flag: is_location_in_scope(
                    location_text,
                    is_remote_flag,
                ),
            )
            scraper_input = ScraperInput(
                site_type=[Site.WORKDAY],
                search_term=company_slug,
                results_wanted=WORKDAY_RESULTS_WANTED,
                request_timeout=WORKDAY_REQUEST_TIMEOUT_SECONDS,
            )
            job_response = workday_scraper.scrape(scraper_input)
            time.sleep(WORKDAY_PACE_DELAY_SECONDS)
            return job_response

    def do_scrape():
        return scrape_jobs(
            site_name=[platform_name],
            search_term=company_slug,
            results_wanted=100,
            verbose=2 if IS_VERBOSE else 1,
        )

    try:
        raw_count = 0
        if platform_name.lower() == Site.WORKDAY.value:
            workday_response = do_workday_scrape()
            workday_posts = workday_response.jobs if workday_response and workday_response.jobs else []
            raw_count = len(workday_posts)
            for job_post in workday_posts:
                normalized_post = normalize_job_post(job_post, platform_name, company_slug)
                is_remote_flag = getattr(job_post, "is_remote", False) or "remote" in normalized_post["location"].lower()
                if is_location_in_scope(
                    normalized_post["location"],
                    is_remote_flag,
                    normalized_post.get("raw_description", ""),
                ):
                    extracted_jobs.append(normalized_post)
                else:
                    logger.debug(f"[{platform_name}:{company_slug}] Filtered out '{normalized_post['title']}' at '{normalized_post['location']}' (not in scope)")
        else:
            scraped_dataframe = retry_with_backoff(do_scrape, 3, 5, f"[{platform_name}:{company_slug}]")
            if scraped_dataframe is not None and not scraped_dataframe.empty:
                raw_count = len(scraped_dataframe)
                for job_row in scraped_dataframe.itertuples():
                    normalized_post = normalize_job_post(job_row, platform_name, company_slug)
                    is_remote_flag = getattr(job_row, "is_remote", False) or "remote" in normalized_post["location"].lower()
                    if is_location_in_scope(
                        normalized_post["location"],
                        is_remote_flag,
                        normalized_post.get("raw_description", ""),
                    ):
                        extracted_jobs.append(normalized_post)
                    else:
                        logger.debug(f"[{platform_name}:{company_slug}] Filtered out '{normalized_post['title']}' at '{normalized_post['location']}' (not in scope)")

        execution_status = "success"
        elapsed = time.time() - start_time
        logger.info(f"[{platform_name}:{company_slug}] Scraped {raw_count} raw → {len(extracted_jobs)} in-scope jobs in {elapsed:.1f}s")
        if extracted_jobs and run_id:
            stream_ingest_jobs(extracted_jobs, run_id)
    except Exception as e:
        logger.error(f"[{platform_name}:{company_slug}] Scrape failed, skipping: {type(e).__name__}: {e}")

    return {
        "company": company_slug,
        "platform": platform_name,
        "jobs": extracted_jobs,
        "status": execution_status,
    }


NON_JOB_TITLES = frozenset([
    "careers", "jobs", "apply", "view all", "learn more",
    "explore", "explore opportunities", "explore all jobs", "see all",
    "see open roles", "open roles", "open positions", "search jobs",
    "browse jobs", "browse all", "apply now", "join us", "join our team",
    "about us", "about our company", "our culture", "culture and values",
    "culture", "benefits", "perks", "benefits and perks", "inclusion",
    "diversity", "dei", "diversity, equity and inclusion", "veterans",
    "military", "indigenous", "students", "early career", "early careers",
    "university programs", "university recruiting", "our teams", "meet our teams",
    "teams", "life at", "working at", "areas of work", "areas of opportunity",
    "overview", "faq", "faqs", "privacy", "privacy policy", "terms", "terms of use",
    "start your career", "find your future", "candidate experience", "application hints",
    "hints & tips", "corporate & operations", "trade jobs", "tech jobs",
    "field ops jobs", "headquarters jobs", "women in operations", "retail and consumer",
    "resources and industrials", "government and defence", "aviation services",
    "current employees", "talent community", "general inquiry", "contact us",
    "subscribe", "newsletter", "sign in", "login", "register", "create account",
    "saved jobs", "job alerts",
])

NON_JOB_URL_SEGMENTS = frozenset([
    "/teams", "/our-teams", "/about", "/culture", "/benefits", "/inclusion",
    "/diversity", "/dei", "/students", "/internships", "/military", "/veterans",
    "/indigenous", "/locations", "/faq", "/faqs", "/privacy", "/terms",
    "/career-path", "/areas-work", "/find-your-future", "/candidate-experience",
    "/application-hints", "/overview", "/life-at", "/working-at", "/values",
    "/university", "/portal", "/home", "/blog", "/press", "/contact",
    "/login", "/signin", "/register", "/alerts",
])


def is_valid_direct_career_post(normalized_post: dict) -> bool:
    """
    Validates whether a normalized post from direct careers represents an authentic job posting.

    Rejects navigation links, culture pages, synthetic descriptions, and postings lacking
    substantive job descriptions of at least 80 characters.
    """
    title = (normalized_post.get("title") or "").strip()
    if len(title) < 4 or len(title) > 120:
        return False

    title_lower = title.lower()
    if title_lower in NON_JOB_TITLES:
        return False

    generic_prefixes = (
        "learn more", "explore", "view all", "see all",
        "about ", "working at", "life at", "join us",
    )
    if title_lower.startswith(generic_prefixes):
        return False

    if not any(character.isalpha() for character in title):
        return False

    job_url = (normalized_post.get("absolute_url") or "").strip().lower()
    if not job_url.startswith(("http://", "https://")):
        return False

    if any(segment in job_url for segment in NON_JOB_URL_SEGMENTS):
        return False

    description = (normalized_post.get("description_text") or "").strip()
    if len(description) < 80:
        return False

    synthetic_prefixes = (
        "direct career posting from ",
        "embedded ats posting from ",
        "direct posting from ",
    )
    if description.lower().startswith(synthetic_prefixes):
        return False

    return True


def process_direct_career_company(
    company_name: str,
    career_url: str,
    direct_careers_scraper: DirectCareers | None = None,
    run_id: str | None = None,
) -> dict:
    """
    Scrapes a single direct company career page with an isolated 3-minute timeout and streams in-scope jobs immediately.
    """
    logger.info(f"[direct_careers:{company_name}] Starting scrape ({career_url})")
    start_time = time.time()
    extracted_jobs = []
    execution_status = "failed"
    local_scraper = direct_careers_scraper or DirectCareers()

    def do_scrape():
        return local_scraper.scrape_single_company(
            company_name=company_name,
            career_url=career_url,
            description_format=DescriptionFormat.MARKDOWN,
        )

    sub_executor = ThreadPoolExecutor(max_workers=1)
    company_jobs = []
    try:
        future = sub_executor.submit(do_scrape)
        company_jobs = future.result(timeout=180)
        sub_executor.shutdown(wait=False)
        if company_jobs:
            for job in company_jobs:
                raw_url = getattr(job, "job_url", None) or getattr(job, "url", None) or getattr(job, "absolute_url", None) or ""
                discovered_ats = extract_ats_slug(str(raw_url))
                if discovered_ats:
                    register_discovered_ats_slug(discovered_ats[0], discovered_ats[1])

                normalized_post = normalize_job_post(job, Site.DIRECT_CAREERS.value, company_name)
                if not is_valid_direct_career_post(normalized_post):
                    logger.debug(
                        f"[direct_careers:{company_name}] Discarded non-job post '{normalized_post.get('title')}' at '{normalized_post.get('absolute_url')}'"
                    )
                    continue

                is_remote_flag = getattr(job, "is_remote", False) or "remote" in normalized_post["location"].lower()
                if is_location_in_scope(
                    normalized_post["location"],
                    is_remote_flag,
                    normalized_post.get("raw_description", ""),
                ):
                    extracted_jobs.append(normalized_post)
                else:
                    logger.debug(
                        f"[direct_careers:{company_name}] Filtered out '{normalized_post['title']}' at '{normalized_post['location']}' (not in scope)"
                    )
        execution_status = "success"
    except TimeoutError:
        sub_executor.shutdown(wait=False, cancel_futures=True)
        logger.warning(f"[direct_careers:{company_name}] Timed out after 180s (3 min), skipping.")
    except Exception as scrape_error:
        sub_executor.shutdown(wait=False, cancel_futures=True)
        logger.error(f"[direct_careers:{company_name}] Scrape error: {type(scrape_error).__name__}: {scrape_error}")

    elapsed = time.time() - start_time
    logger.info(
        f"[direct_careers:{company_name}] Scraped {len(company_jobs)} raw → {len(extracted_jobs)} in-scope jobs in {elapsed:.1f}s"
    )

    if extracted_jobs and run_id:
        stream_ingest_jobs(extracted_jobs, run_id)

    return {
        "company": company_name,
        "platform": "direct_careers",
        "jobs": extracted_jobs,
        "status": execution_status,
    }


def validate_proxy(proxy_url: str, probe_timeout_seconds: float = 3.0) -> bool:
    """
    Validates proxy reachability using a lightweight HTTP probe to verify network connectivity.
    """
    if not proxy_url:
        return True
    try:
        probe_response = requests.head(
            "https://www.linkedin.com/robots.txt",
            proxies={"http": proxy_url, "https": proxy_url},
            timeout=probe_timeout_seconds,
            headers={
                "User-Agent": "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36",
            },
        )
        return probe_response.status_code in [200, 301, 302, 404]
    except Exception as probe_error:
        logger.warning(
            f"[proxy_health] Proxy {proxy_url} failed connectivity probe: {type(probe_error).__name__}: {probe_error}"
        )
        return False


def filter_healthy_proxies(proxy_urls: list[str], probe_timeout_seconds: float = 3.0) -> list[str]:
    """
    Probes configured proxy URLs concurrently and filters out unreachable or failing instances.
    """
    if not proxy_urls:
        return []
    healthy_proxies = []
    with ThreadPoolExecutor(max_workers=len(proxy_urls)) as probe_executor:
        probe_futures = {
            probe_executor.submit(validate_proxy, proxy_url, probe_timeout_seconds): proxy_url
            for proxy_url in proxy_urls
        }
        for probe_future in probe_futures:
            candidate_proxy = probe_futures[probe_future]
            try:
                if probe_future.result():
                    healthy_proxies.append(candidate_proxy)
                else:
                    logger.warning(f"[enrichment] Discarding unhealthy proxy from route pool: {candidate_proxy}")
            except Exception as probe_execution_error:
                logger.warning(f"[enrichment] Probe failed for {candidate_proxy}: {probe_execution_error}")
    return healthy_proxies


def parse_linkedin_detail_response(
    detail_response: requests.Response,
    job_identifier: str,
) -> tuple[dict | None, int]:
    """
    Parses LinkedIn job detail response into structured description payload or error status.
    """
    if detail_response.status_code == 429:
        logger.warning(f"[enrichment] Rate limited (429) on job {job_identifier}")
        return None, 429

    if detail_response.status_code in (404, 410):
        logger.info(f"[enrichment] Job {job_identifier} returned HTTP {detail_response.status_code} (deleted/expired)")
        return None, detail_response.status_code

    if detail_response.status_code != 200:
        return None, detail_response.status_code

    resolved_url_lower = (detail_response.url or "").lower()
    if "expired_jd_redirect" in resolved_url_lower:
        logger.info(f"[enrichment] Job {job_identifier} redirected to expired_jd_redirect, marking 410 expired")
        return None, 410

    blocked_redirect_markers = [
        "linkedin.com/signup",
        "linkedin.com/authwall",
        "linkedin.com/checkpoint",
    ]
    if any(marker in resolved_url_lower for marker in blocked_redirect_markers):
        logger.info(f"[enrichment] Job {job_identifier} redirected to auth wall, skipping")
        return None, 200

    detail_soup = BeautifulSoup(detail_response.text, "html.parser")
    description_element = detail_soup.find(
        "div",
        class_=lambda class_name: class_name and "show-more-less-html__markup" in class_name,
    )
    if description_element is None:
        description_element = (
            detail_soup.select_one(".description__text")
            or detail_soup.select_one(".show-more-less-html")
            or detail_soup.select_one(".decoratedJobPosting__details")
            or detail_soup.select_one(".core-section-container__content")
            or detail_soup.select_one("section.description")
            or detail_soup.select_one(".jobs-box__html-content")
        )

    if description_element is not None:
        for button_element in description_element.find_all(
            ["button", "span"],
            class_=lambda class_name: class_name and "show-more-less" in class_name,
        ):
            button_element.decompose()

        description_text = description_element.get_text("\n", strip=True)
        if description_text:
            logger.debug(f"[enrichment] Got description for job {job_identifier} ({len(description_text)} chars)")
            return {
                "id": job_identifier,
                "description_text": description_text,
            }, 200

    logger.debug(f"[enrichment] No description element found for job {job_identifier}")
    return None, 200


def fetch_single_linkedin_description(
    job_record: dict,
    enrichment_session: requests.Session,
    halt_event: threading.Event | None = None,
    proxy_url: str | None = None,
) -> tuple[dict | None, int, bool]:
    """
    Fetches and parses a single LinkedIn job description with random jitter delay and in-flight direct fallback.
    Returns a tuple of description payload, HTTP status code, and proxy failure boolean flag.
    """
    if halt_event is not None and halt_event.is_set():
        return None, 429, False

    job_identifier = job_record.get("id")
    job_url = job_record.get("url", "")
    if not job_identifier or not job_url:
        return None, 200, False

    linkedin_id_match = re.search(r"/view/(?:[a-zA-Z0-9-]+-)?(\d+)", job_url)
    if not linkedin_id_match:
        return None, 200, False
    linkedin_job_identifier = linkedin_id_match.group(1)

    logger.debug(f"[enrichment] Fetching description for job {job_identifier} ({job_url}) via proxy={proxy_url or 'direct'}")
    jitter_delay = random.uniform(1.0, 1.5) if proxy_url else random.uniform(1.5, 2.3)
    time.sleep(jitter_delay)

    if halt_event is not None and halt_event.is_set():
        return None, 429, False

    guest_detail_url = f"https://www.linkedin.com/jobs-guest/jobs/api/jobPosting/{linkedin_job_identifier}"
    target_detail_url = f"https://www.linkedin.com/jobs/view/{linkedin_job_identifier}"
    request_proxies = {"http": proxy_url, "https": proxy_url} if proxy_url else None

    try:
        guest_response = enrichment_session.get(
            guest_detail_url,
            timeout=12,
            proxies=request_proxies,
        )
        parsed_payload, status_code = parse_linkedin_detail_response(guest_response, job_identifier)
        if parsed_payload is not None or status_code == 429:
            return parsed_payload, status_code, False

        detail_response = enrichment_session.get(
            target_detail_url,
            timeout=12,
            proxies=request_proxies,
        )
        parsed_payload, status_code = parse_linkedin_detail_response(detail_response, job_identifier)
        return parsed_payload, status_code, False
    except (requests.exceptions.ProxyError, requests.exceptions.ConnectTimeout, requests.exceptions.ConnectionError) as proxy_error:
        if proxy_url:
            logger.warning(
                f"[enrichment] Proxy {proxy_url} failed on job {job_identifier} ({type(proxy_error).__name__}). Retrying via direct connection."
            )
            try:
                direct_fallback_response = enrichment_session.get(
                    target_detail_url,
                    timeout=12,
                    proxies=None,
                )
                parsed_payload, status_code = parse_linkedin_detail_response(direct_fallback_response, job_identifier)
                return parsed_payload, status_code, True
            except Exception as fallback_error:
                logger.error(
                    f"[enrichment] Direct fallback also failed on job {job_identifier}: {type(fallback_error).__name__}: {fallback_error}"
                )
                return None, 0, True
        logger.error(f"[enrichment] Connection failure on job {job_identifier}: {type(proxy_error).__name__}: {proxy_error}")
        return None, 0, False
    except Exception as general_error:
        logger.error(f"[enrichment] Exception on job {job_identifier}: {type(general_error).__name__}: {general_error}")
        return None, 0, False


def enrich_linkedin_descriptions(
    cooldown_seconds: int = 5,
    batch_size: int = 50,
    max_jobs: int | None = None,
    since_minutes: int = 1440,
    max_workers: int | None = None,
    max_retries_per_job: int = 3,
) -> int:
    """
    Fetches job descriptions for LinkedIn jobs with empty descriptions using paced execution, dynamic proxy routing, and retry requeueing.
    """
    if max_jobs is not None and max_jobs <= 0:
        return 0

    healthy_proxies = filter_healthy_proxies(PROXIES)
    if PROXIES and not healthy_proxies:
        logger.warning("[enrichment] All configured proxies failed health checks. Falling back entirely to direct connection.")
    elif healthy_proxies:
        logger.info(f"[enrichment] Active healthy routes: {len(healthy_proxies)} proxies + 1 direct connection")

    active_routes = [None] + healthy_proxies
    consecutive_proxy_failures = {proxy: 0 for proxy in healthy_proxies}
    proxy_cooldown_expiry: dict[str, float] = {}

    request_headers = {
        "X-Ingest-Key": INGEST_API_KEY,
    }

    if cooldown_seconds > 0:
        logger.info(f"[enrichment] Waiting {cooldown_seconds}s cooldown before fetching LinkedIn descriptions...")
        time.sleep(cooldown_seconds)

    enrichment_session = requests.Session()
    enrichment_session.headers.update(
        {
            "User-Agent": "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36",
            "Accept": "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
            "Accept-Language": "en-US,en;q=0.9",
        }
    )

    total_enriched_count = 0
    total_expired_pruned = 0
    authwall_or_empty_skips = 0
    network_error_count = 0
    resolved_job_identifiers = set()
    job_attempt_counts: dict[str, int] = {}
    consecutive_rate_limits = 0
    halt_event = threading.Event()
    db_offset = 0
    seen_exhausted_pages: set[tuple[str, ...]] = set()

    while not halt_event.is_set():
        if max_jobs is not None and total_enriched_count >= max_jobs:
            break

        current_timestamp = time.time()
        for cooled_proxy, expiry_time in list(proxy_cooldown_expiry.items()):
            if current_timestamp >= expiry_time:
                if validate_proxy(cooled_proxy, probe_timeout_seconds=2.0):
                    logger.info(f"[enrichment] Cooled proxy {cooled_proxy} passed health check; restored to active routes.")
                    if cooled_proxy not in active_routes:
                        active_routes.append(cooled_proxy)
                    consecutive_proxy_failures[cooled_proxy] = 0
                    del proxy_cooldown_expiry[cooled_proxy]
                else:
                    proxy_cooldown_expiry[cooled_proxy] = current_timestamp + 180

        current_batch_limit = batch_size
        if max_jobs is not None:
            remaining_quota = max_jobs - total_enriched_count
            current_batch_limit = min(batch_size, remaining_quota)

        pending_endpoint = (
            f"{BACKEND_API_URL}/scraper/jobs-without-description?source=linkedin&limit={current_batch_limit}&since_minutes={since_minutes}&offset={db_offset}"
        )
        pending_jobs = []
        for fetch_attempt in range(3):
            try:
                response = requests.get(pending_endpoint, headers=request_headers, timeout=30)
                if response.status_code == 200:
                    pending_jobs = response.json().get("data", [])
                    break
                logger.warning(
                    f"[enrichment] Backend returned status {response.status_code} when fetching pending jobs on attempt {fetch_attempt + 1}"
                )
                time.sleep(2.0 * (fetch_attempt + 1))
            except Exception as fetch_error:
                logger.warning(
                    f"[enrichment] Attempt {fetch_attempt + 1} failed to fetch pending jobs: {type(fetch_error).__name__}: {fetch_error}"
                )
                time.sleep(2.0 * (fetch_attempt + 1))

        if not pending_jobs:
            break

        eligible_jobs = [
            job_record for job_record in pending_jobs
            if job_record.get("id") not in resolved_job_identifiers
            and job_attempt_counts.get(job_record.get("id", ""), 0) < max_retries_per_job
        ]
        if not eligible_jobs:
            page_signature = tuple(str(job_record.get("id", "")) for job_record in pending_jobs)
            if len(pending_jobs) < current_batch_limit or page_signature in seen_exhausted_pages:
                break
            seen_exhausted_pages.add(page_signature)
            db_offset += len(pending_jobs)
            logger.info(f"[enrichment] Advancing pagination offset to {db_offset} past {len(pending_jobs)} resolved/max-retried listings.")
            continue

        page_signature = tuple(str(job_record.get("id", "")) for job_record in pending_jobs)

        logger.info(f"[enrichment] Fetched batch of {len(eligible_jobs)} pending LinkedIn jobs")

        jobs_to_process = eligible_jobs
        if max_jobs is not None:
            remaining_quota = max_jobs - total_enriched_count
            jobs_to_process = eligible_jobs[:remaining_quota]

        for job_record in jobs_to_process:
            record_id = job_record.get("id")
            if record_id:
                job_attempt_counts[record_id] = job_attempt_counts.get(record_id, 0) + 1

        batch_enriched_updates = []
        batch_completed_ids = []
        batch_expired_ids = []
        effective_workers = len(active_routes) if max_workers is None else min(max_workers, len(active_routes))
        actual_workers = max(1, min(effective_workers, len(jobs_to_process)))
        rate_limit_occurred_in_batch = False

        with ThreadPoolExecutor(max_workers=actual_workers) as pool_executor:
            future_to_job_and_route = {
                pool_executor.submit(
                    fetch_single_linkedin_description,
                    job_record,
                    enrichment_session,
                    halt_event,
                    active_routes[job_index % len(active_routes)],
                ): (job_record, active_routes[job_index % len(active_routes)])
                for job_index, job_record in enumerate(jobs_to_process)
            }
            for future in future_to_job_and_route:
                job_record, route_used = future_to_job_and_route[future]
                job_identifier = job_record.get("id", "")
                update_payload, status_code, proxy_failed = future.result()

                if route_used is not None:
                    if proxy_failed:
                        consecutive_proxy_failures[route_used] = (
                            consecutive_proxy_failures.get(route_used, 0) + 1
                        )
                        if consecutive_proxy_failures[route_used] >= 2 and route_used in active_routes:
                            active_routes.remove(route_used)
                            proxy_cooldown_expiry[route_used] = time.time() + 180
                            logger.warning(
                                f"[enrichment] Evicted failing proxy {route_used} to cooldown (2 consecutive errors). "
                                f"Remaining active routes: {len(active_routes)}"
                            )
                    else:
                        consecutive_proxy_failures[route_used] = 0

                if status_code == 429:
                    rate_limit_occurred_in_batch = True
                    consecutive_rate_limits += 1
                    logger.warning(
                        f"[enrichment] Rate limited (429) on job {job_identifier}, consecutive={consecutive_rate_limits}. Requeuing."
                    )
                    if route_used is not None and route_used in active_routes:
                        active_routes.remove(route_used)
                        proxy_cooldown_expiry[route_used] = time.time() + 120
                        logger.warning(
                            f"[enrichment] Putting rate-limited proxy {route_used} into cooldown. Remaining active: {len(active_routes)}"
                        )
                    continue

                if update_payload is not None:
                    batch_enriched_updates.append(update_payload)
                    batch_completed_ids.append(job_identifier)
                elif status_code in (404, 410):
                    batch_expired_ids.append(job_identifier)
                elif status_code == 200:
                    authwall_or_empty_skips += 1
                    resolved_job_identifiers.add(job_identifier)
                else:
                    if status_code == 0:
                        network_error_count += 1
                    if job_attempt_counts.get(job_identifier, 0) >= max_retries_per_job:
                        resolved_job_identifiers.add(job_identifier)

        if rate_limit_occurred_in_batch:
            backoff_delay = min(60.0, 10.0 * (1.5 ** min(consecutive_rate_limits, 4)) + random.uniform(1.0, 4.0))
            if consecutive_rate_limits >= 3 * max(1, len(active_routes)):
                logger.info(
                    f"[enrichment] Encountered persistent 429 rate limit ({consecutive_rate_limits} consecutive), backing off for {backoff_delay:.1f}s before resuming."
                )
            time.sleep(backoff_delay)
        else:
            consecutive_rate_limits = 0

        if batch_enriched_updates or batch_expired_ids:
            enrich_endpoint = f"{BACKEND_API_URL}/scraper/enrich-descriptions"
            post_succeeded = False
            for post_attempt in range(3):
                try:
                    update_response = requests.post(
                        enrich_endpoint,
                        json={
                            "updates": batch_enriched_updates,
                            "expired_ids": batch_expired_ids,
                        },
                        headers=request_headers,
                        timeout=60,
                    )
                    if update_response.status_code == 200:
                        total_enriched_count += len(batch_enriched_updates)
                        total_expired_pruned += len(batch_expired_ids)
                        resolved_job_identifiers.update(batch_completed_ids)
                        resolved_job_identifiers.update(batch_expired_ids)
                        logger.info(
                            f"[enrichment] Synced {len(batch_enriched_updates)} LinkedIn descriptions and pruned {len(batch_expired_ids)} expired postings ({total_enriched_count} enriched, {total_expired_pruned} pruned total)."
                        )
                        post_succeeded = True
                        break
                    logger.warning(
                        f"[enrichment] Backend POST returned status {update_response.status_code} on attempt {post_attempt + 1}"
                    )
                    time.sleep(2.0 * (post_attempt + 1))
                except Exception as enrich_post_error:
                    logger.error(
                        f"[enrichment] Attempt {post_attempt + 1} failed to POST description batch to backend: {type(enrich_post_error).__name__}: {enrich_post_error}"
                    )
                    time.sleep(2.0 * (post_attempt + 1))

            if not post_succeeded:
                logger.error(
                    f"[enrichment] Failed to persist batch ({len(batch_enriched_updates)} updates, {len(batch_expired_ids)} expired) after 3 attempts. Retrying jobs in subsequent batches."
                )

        if not batch_enriched_updates and not batch_expired_ids and all(
            (rid := job_record.get("id", "")) in resolved_job_identifiers
            or job_attempt_counts.get(rid, 0) >= max_retries_per_job
            for job_record in pending_jobs
        ):
            if len(pending_jobs) < current_batch_limit:
                break
            seen_exhausted_pages.add(page_signature)
            db_offset += len(pending_jobs)

        if halt_event.is_set():
            break

    logger.info(
        f"[enrichment] Pass complete: {total_enriched_count} descriptions updated, "
        f"{total_expired_pruned} expired postings pruned, "
        f"{authwall_or_empty_skips} authwall/empty skips, {network_error_count} network errors"
    )
    if total_enriched_count == 0 and (authwall_or_empty_skips >= 5 or network_error_count >= 5):
        logger.warning(
            f"[enrichment] ALERT: LinkedIn JD extraction yielded 0 descriptions across "
            f"{authwall_or_empty_skips} empty/authwall responses and {network_error_count} network errors; selectors or proxies may be broken."
        )
    return total_enriched_count


ORACLE_CLOUD_TENANTS: list[dict] = [
    {"tenant": "jpmc",   "host": "jpmc.fa.oraclecloud.com",     "site_number": "CX_1001", "company": "JPMorgan Chase"},
    {"tenant": "oracle", "host": "eeho.fa.us2.oraclecloud.com", "site_number": "CX_1",    "company": "Oracle"},
]

ORACLE_CLOUD_TECH_KEYWORDS = [
    "software engineer",
    "backend engineer",
    "cloud engineer",
    "devops engineer",
    "platform engineer",
    "data engineer",
    "site reliability engineer",
]


def resolve_oracle_host(tenant: str, explicit_host: str | None = None) -> str:
    """
    Resolves the full Oracle Cloud HCM hostname from an explicit host or tenant slug.
    """
    if explicit_host:
        return explicit_host.strip().lower()
    cleaned = tenant.strip().lower()
    if ".fa." in cleaned:
        return f"{cleaned}.oraclecloud.com"
    return f"{cleaned}.fa.oraclecloud.com"


def probe_oracle_cloud_site_number(tenant: str, host: str | None = None) -> str | None:
    """
    Probes the Oracle Cloud HCM CandidateExperience portal for a given tenant to discover
    its site number by following the redirect from the careers landing page.
    Returns the site number string (e.g. 'CX_1001') or None if the tenant is unreachable.
    """
    resolved_host = resolve_oracle_host(tenant, host)
    probe_url = f"https://{resolved_host}/hcmUI/CandidateExperience/en/sites/CX_1"
    site_number_pattern = re.compile(r"/sites/(CX_\d+)", re.IGNORECASE)
    try:
        response = HTTP_PROBE_SESSION.get(probe_url, timeout=5, allow_redirects=True)
        site_match = site_number_pattern.search(response.url)
        if site_match:
            return site_match.group(1)
        text_match = site_number_pattern.search(response.text[:4000])
        if text_match:
            return text_match.group(1)
    except Exception as probe_error:
        logger.debug(f"[oracle-probe] Tenant '{tenant}' probe failed: {type(probe_error).__name__}: {probe_error}")
    return None


ORACLE_SITE_NUMBER_CACHE: dict[str, str] = {}
UNREACHABLE_ORACLE_HOSTS: set[str] = set()
ORACLE_SITE_CACHE_LOCK = threading.Lock()


def resolve_oracle_site_number(tenant: str, fallback_site_number: str, host: str | None = None) -> str:
    """
    Resolves the Oracle Cloud CandidateExperience site number for a tenant.
    Consults an in-memory cache first, probing the live portal on cache miss.
    """
    with ORACLE_SITE_CACHE_LOCK:
        if tenant in ORACLE_SITE_NUMBER_CACHE:
            return ORACLE_SITE_NUMBER_CACHE[tenant]

    discovered = probe_oracle_cloud_site_number(tenant, host=host)
    resolved = discovered or fallback_site_number

    with ORACLE_SITE_CACHE_LOCK:
        ORACLE_SITE_NUMBER_CACHE[tenant] = resolved

    return resolved


def scrape_single_oracle_cloud_tenant(
    tenant_config: dict,
    keyword: str,
    run_id: str | None,
    source_stats_callback,
) -> list[dict]:
    """
    Scrapes a single Oracle Cloud HCM tenant for a given keyword, normalizes results,
    streams in-scope jobs to the backend, and calls the telemetry callback.
    """
    tenant = tenant_config["tenant"]
    resolved_host = resolve_oracle_host(tenant, tenant_config.get("host"))
    telemetry_key = f"oracle_cloud:{tenant}:{keyword}"
    with ORACLE_SITE_CACHE_LOCK:
        if resolved_host in UNREACHABLE_ORACLE_HOSTS:
            source_stats_callback(telemetry_key, 0, 0.0, "Skipped unreachable host")
            return []

    fallback_site_number = tenant_config.get("site_number", "CX_1001")
    site_number = resolve_oracle_site_number(tenant, fallback_site_number, host=resolved_host)
    company_name = tenant_config["company"]
    start_time = time.time()
    extracted_jobs: list[dict] = []

    try:
        try:
            scraper = OracleCloud(
                tenant=tenant,
                site_number=site_number,
                company_name=company_name,
                host=resolved_host,
                user_agent=USER_AGENT,
            )
        except TypeError:
            scraper = OracleCloud(
                tenant=tenant,
                site_number=site_number,
                company_name=company_name,
                user_agent=USER_AGENT,
            )
        scraper_input = ScraperInput(
            site_type=[Site.ORACLE_CLOUD],
            search_term=keyword,
            results_wanted=100,
            is_remote=False,
        )
        job_response = scraper.scrape(scraper_input)
        for job_post in job_response.jobs:
            normalized = normalize_job_post(job_post, Site.ORACLE_CLOUD.value, company_name)
            is_remote_flag = getattr(job_post, "is_remote", False) or "remote" in normalized["location"].lower()
            if is_location_in_scope(
                normalized["location"],
                is_remote_flag,
                normalized.get("raw_description", ""),
            ):
                extracted_jobs.append(normalized)
        elapsed = time.time() - start_time
        logger.info(f"[oracle_cloud:{tenant}] '{keyword}' → {len(extracted_jobs)} in-scope jobs in {elapsed:.1f}s")
        source_stats_callback(telemetry_key, len(extracted_jobs), elapsed, None)
    except (ConnectionError, TimeoutError, OSError) as net_error:
        elapsed = time.time() - start_time
        with ORACLE_SITE_CACHE_LOCK:
            UNREACHABLE_ORACLE_HOSTS.add(resolved_host)
        logger.warning(f"[oracle_cloud:{tenant}] Unreachable host {resolved_host}; caching skip: {net_error}")
        source_stats_callback(telemetry_key, 0, elapsed, str(net_error))
    except Exception as tenant_error:
        elapsed = time.time() - start_time
        logger.error(f"[oracle_cloud:{tenant}] '{keyword}' failed: {type(tenant_error).__name__}: {tenant_error}")
        source_stats_callback(telemetry_key, 0, elapsed, str(tenant_error))

    if extracted_jobs and run_id:
        stream_ingest_jobs(extracted_jobs, run_id)

    return extracted_jobs


def run_orchestration(target_platform: str | None = None) -> dict:
    """
    Executes the entire job scraping, career page discovery, and ingestion pipeline concurrently.
    """
    ensure_dir(DATA_DIR)

    if target_platform is None:
        target_platform = os.environ.get("TARGET_SITE")
    if target_platform:
        target_platform = target_platform.strip().lower()

    active_ats_platform_slugs = fetch_ats_slugs()

    with KNOWN_ATS_LOCK:
        KNOWN_ATS_CACHE.clear()
        for plat, slug_list in active_ats_platform_slugs.items():
            for existing_slug in slug_list:
                KNOWN_ATS_CACHE.add((plat.strip().lower(), existing_slug.strip().lower()))
    
    total_ats_count = sum(len(slugs) for slugs in active_ats_platform_slugs.values())
    keyword_count = len(KEYWORDS)
    site_lists_active = []
    if target_platform is None or target_platform not in active_ats_platform_slugs:
        site_lists_active.append("board")
    if total_ats_count > 0:
        site_lists_active.append("ats")
        
    logger.info(f"[orchestrator] Startup: fetched ATS slugs across {len(active_ats_platform_slugs)} platforms, keywords={keyword_count}, site_lists_active={site_lists_active}")

    global SEEN_STREAM_KEYS, STREAM_AGGREGATED_JOBS, TOTAL_STREAM_JOBS_ADDED
    with STREAM_INGEST_LOCK:
        SEEN_STREAM_KEYS.clear()
        STREAM_AGGREGATED_JOBS.clear()
        TOTAL_STREAM_JOBS_ADDED = 0

    run_identifier = start_run()
    if run_identifier is None:
        raise RuntimeError(
            "Backend rejected /scraper/start — check INGEST_API_KEY and that the backend is reachable. Aborting run."
        )
    aggregated_raw_jobs = []
    run_manifest = []
    source_statistics = {}
    source_stats_lock = threading.Lock()

    def record_source_telemetry(source_key: str, jobs_count: int, elapsed_seconds: float, error_detail: str | None = None) -> None:
        with source_stats_lock:
            source_statistics[source_key] = {
                "jobs_found": jobs_count,
                "duration_seconds": round(elapsed_seconds, 2),
                "error": error_detail,
            }

    orchestration_exception: Exception | None = None

    try:
        with ThreadPoolExecutor(max_workers=MAX_WORKERS) as primary_executor:
            if target_platform is None:
                discovery_future = primary_executor.submit(probe_unmapped_companies, MAX_WORKERS, 10000)
            else:
                discovery_future = None

            company_futures = []
            for platform_name, company_slugs in active_ats_platform_slugs.items():
                if platform_name == Site.ORACLE_CLOUD.value or platform_name.lower() in SKIPPED_ATS_PLATFORMS:
                    continue
                if target_platform is not None and target_platform != platform_name:
                    continue
                for company_slug in company_slugs:
                    company_futures.append(
                        primary_executor.submit(process_company, company_slug, platform_name, run_identifier)
                    )

            board_raw_jobs_lock = threading.Lock()

            def scrape_board_site_keyword(
                target_site: Site,
                search_query: str,
                target_location: str | None,
                is_remote_search: bool,
            ) -> None:
                """
                Scrapes a single job board for a designated search query and location with 5-minute timeout.
                """
                telemetry_key = f"{target_site.value}:{search_query}:{target_location or 'remote'}"
                logger.info(f"[{telemetry_key}] Submitting board scrape")
                start_timestamp = time.time()
                
                def do_board_scrape():
                    sub_executor = ThreadPoolExecutor(max_workers=1)
                    try:
                        scraping_arguments = {
                            "site_name": [target_site],
                            "search_term": search_query,
                            "results_wanted": 200,
                            "hours_old": 24,
                            "verbose": 2 if IS_VERBOSE else 1,
                        }
                        if target_location:
                            scraping_arguments["location"] = target_location
                        if is_remote_search:
                            scraping_arguments["is_remote"] = True
                        is_india_target = target_location == "India" or target_location in INDIA_HUB_CITIES
                        if target_site == Site.INDEED and is_india_target:
                            scraping_arguments["country_indeed"] = "india"
                        if target_site == Site.LINKEDIN:
                            scraping_arguments["linkedin_fetch_description"] = False
                            with LINKEDIN_QUERY_LOCK:
                                future_result = sub_executor.submit(scrape_jobs, **scraping_arguments)
                                scraped_dataframe = future_result.result(timeout=REQUEST_TIMEOUT)
                                time.sleep(2.0)
                        elif target_site == Site.MICROSOFT:
                            with MICROSOFT_RATE_LIMIT_SEMAPHORE:
                                future_result = sub_executor.submit(scrape_jobs, **scraping_arguments)
                                scraped_dataframe = future_result.result(timeout=REQUEST_TIMEOUT)
                                time.sleep(0.5)
                        else:
                            future_result = sub_executor.submit(scrape_jobs, **scraping_arguments)
                            scraped_dataframe = future_result.result(timeout=REQUEST_TIMEOUT)
                        sub_executor.shutdown(wait=False)
                        return scraped_dataframe
                    except Exception as execution_err:
                        sub_executor.shutdown(wait=False, cancel_futures=True)
                        raise execution_err

                caught_error = None
                scraped_dataframe = None
                try:
                    scraped_dataframe = retry_with_backoff(do_board_scrape, 2, 10, f"[{telemetry_key}]")
                except Exception as e:
                    caught_error = str(e)
                    logger.error(f"[{telemetry_key}] Failed after retries: {type(e).__name__}: {str(e)}")

                elapsed_time = time.time() - start_timestamp

                if scraped_dataframe is None or scraped_dataframe.empty:
                    logger.info(f"[{telemetry_key}] Returned 0 results (empty dataframe)")
                    record_source_telemetry(telemetry_key, 0, elapsed_time, caught_error)
                    return

                is_india_target = target_location == "India" or target_location in INDIA_HUB_CITIES
                parsed_posts = []
                for job_row in scraped_dataframe.itertuples():
                    site_source = getattr(job_row, "site", target_site.value)
                    normalized_post = normalize_job_post(job_row, site_source)
                    is_remote_flag = (
                        is_remote_search
                        or getattr(job_row, "is_remote", False)
                        or "remote" in normalized_post["location"].lower()
                    )
                    if is_location_in_scope(
                        normalized_post["location"],
                        is_remote_flag,
                        normalized_post.get("raw_description", ""),
                        india_country_hint=(target_site == Site.INDEED and is_india_target),
                    ):
                        parsed_posts.append(normalized_post)

                logger.info(f"[{telemetry_key}] Got {len(scraped_dataframe)} raw → {len(parsed_posts)} in-scope in {elapsed_time:.1f}s")
                record_source_telemetry(telemetry_key, len(parsed_posts), elapsed_time, caught_error)

                if parsed_posts:
                    with board_raw_jobs_lock:
                        aggregated_raw_jobs.extend(parsed_posts)
                    if run_identifier:
                        stream_ingest_jobs(parsed_posts, run_identifier)

            board_futures = []

            if target_platform is None or target_platform not in active_ats_platform_slugs:
                for feed_site in SINGLE_CALL_FEED_SITES:
                    if target_platform is not None and target_platform != feed_site.value:
                        continue
                    is_india_feed = feed_site in INDIA_SINGLE_CALL_SITES
                    board_futures.append(
                        primary_executor.submit(
                            scrape_board_site_keyword,
                            feed_site,
                            "software engineer",
                            "India" if is_india_feed else None,
                            not is_india_feed,
                        )
                    )

                for search_term in KEYWORDS:
                    for india_site in KEYWORD_SEARCHABLE_INDIA_SITES:
                        if target_platform is not None and target_platform != india_site.value:
                            continue
                        board_futures.append(
                            primary_executor.submit(
                                scrape_board_site_keyword, india_site, search_term, "India", False
                            )
                        )
                    for remote_site in KEYWORD_SEARCHABLE_REMOTE_SITES:
                        if target_platform is not None and target_platform != remote_site.value:
                            continue
                        board_futures.append(
                            primary_executor.submit(
                                scrape_board_site_keyword, remote_site, search_term, None, True
                            )
                        )

                if target_platform is None or target_platform == Site.INDEED.value:
                    for city_keyword in CITY_SPLIT_INDIA_KEYWORDS:
                        for city_name in INDIA_HUB_CITIES:
                            board_futures.append(
                                primary_executor.submit(
                                    scrape_board_site_keyword, Site.INDEED, city_keyword, city_name, False
                                )
                            )
            
                active_oracle_tenants = list(ORACLE_CLOUD_TENANTS)
                known_oracle_tenants = {item["tenant"].lower() for item in active_oracle_tenants}
                for discovered_tenant in active_ats_platform_slugs.get(Site.ORACLE_CLOUD.value, []):
                    cleaned_tenant = discovered_tenant.strip().lower()
                    if cleaned_tenant and cleaned_tenant not in known_oracle_tenants:
                        known_oracle_tenants.add(cleaned_tenant)
                        active_oracle_tenants.append({
                            "tenant": cleaned_tenant,
                            "host": resolve_oracle_host(cleaned_tenant),
                            "site_number": "CX_1001",
                            "company": cleaned_tenant.split(".")[0].capitalize(),
                        })
                if target_platform is not None and target_platform != Site.ORACLE_CLOUD.value:
                    active_oracle_tenants = []
                for oracle_tenant_config in active_oracle_tenants:
                    for oracle_keyword in ORACLE_CLOUD_TECH_KEYWORDS:
                        board_futures.append(
                            primary_executor.submit(
                                scrape_single_oracle_cloud_tenant,
                                oracle_tenant_config,
                                oracle_keyword,
                                run_identifier,
                                record_source_telemetry,
                            )
                        )

            logger.info(
                f"[orchestrator] Total futures submitted: {len(company_futures) + len(board_futures)}"
            )

            enrichment_stop_event = threading.Event()
            background_enrichment_future = None
            if (target_platform is None or target_platform == Site.LINKEDIN.value) and board_futures:
                def run_periodic_enrichment() -> None:
                    while not enrichment_stop_event.wait(timeout=180):
                        try:
                            enrich_linkedin_descriptions(
                                cooldown_seconds=2,
                                batch_size=50,
                                max_jobs=100,
                                since_minutes=1440,
                                max_workers=None,
                            )
                        except Exception as periodic_err:
                            logger.debug(f"[enrichment] Background periodic pass skipped: {periodic_err}")

                background_enrichment_future = primary_executor.submit(run_periodic_enrichment)

            for completed_future in as_completed(company_futures):
                execution_result = completed_future.result()
                run_manifest.append(
                    {
                        "company": execution_result["company"],
                        "platform": execution_result["platform"],
                        "job_count": len(execution_result.get("jobs", [])),
                        "status": execution_result["status"],
                    }
                )

            for completed_future in as_completed(board_futures):
                completed_future.result()

            enrichment_stop_event.set()
            if background_enrichment_future is not None:
                try:
                    background_enrichment_future.result()
                except Exception:
                    pass

            if target_platform is None or target_platform == Site.LINKEDIN.value:
                try:
                    logger.info("[orchestrator] Board searches finished. Triggering LinkedIn description enrichment pass...")
                    enrich_linkedin_descriptions(cooldown_seconds=5, max_jobs=None, since_minutes=1440, max_workers=None)
                except Exception as enrichment_err:
                    logger.error(f"[enrichment] Enrichment pass failed: {enrichment_err}")

            if discovery_future is not None:
                try:
                    discovered_count = discovery_future.result()
                    if discovered_count > 0:
                        logger.info(f"[ats-discovery] Successfully identified and registered {discovered_count} new ATS boards during run.")
                except Exception as discovery_error:
                    logger.error(f"[ats-discovery] Discovery worker raised {type(discovery_error).__name__}: {discovery_error}")

        save_json(STREAM_AGGREGATED_JOBS, DATA_DIR / "raw_jobs.json")
        save_json(source_statistics, DATA_DIR / "source_stats.json")
        save_json(run_manifest, DATA_DIR / "manifest.json")
        logger.info(f"[orchestrator] Saved {len(STREAM_AGGREGATED_JOBS)} raw scraped jobs to raw_jobs.json")
        logger.info(f"[orchestrator] Recorded telemetry across {len(source_statistics)} source search combinations.")
        logger.info(f"[orchestrator] Streaming ingestion complete. Total new jobs added to DB: {TOTAL_STREAM_JOBS_ADDED}")

        logger.info(f"[orchestrator] Run complete: {len(STREAM_AGGREGATED_JOBS)} unique jobs scraped, {TOTAL_STREAM_JOBS_ADDED} new jobs ingested to DB")

        if source_statistics:
            logger.info("[orchestrator] Source summary:")
            sorted_stats = sorted(source_statistics.items(), key=lambda x: x[1].get("jobs_found", 0), reverse=True)
            for src_key, stats in sorted_stats:
                err_str = f" ERROR: {stats['error']}" if stats.get("error") else ""
                logger.info(f"  {src_key:<35} →  {stats.get('jobs_found', 0)} jobs  ({stats.get('duration_seconds', 0.0)}s){err_str}")

    except Exception as execution_exception:
        orchestration_exception = execution_exception
        raise execution_exception

    finally:
        if run_identifier:
            final_status = "failed" if orchestration_exception is not None else "success"
            final_error = str(orchestration_exception) if orchestration_exception is not None else None
            finish_run(run_identifier, final_status, final_error, source_statistics, TOTAL_STREAM_JOBS_ADDED)

    return {"status": "success", "manifest": run_manifest, "source_stats": source_statistics}


if __name__ == "__main__":
    if IS_VERBOSE:
        logger.info("[orchestrator] Verbose debug logging active (--verbose)")

    if "--test" in sys.argv:
        KEYWORDS[:] = ["golang developer", "backend engineer"]
        logger.info(f"[orchestrator] Running in TEST mode. Keywords reduced to: {KEYWORDS}")

    if "--enrich-only" in sys.argv:
        logger.info("[orchestrator] Running LinkedIn description enrichment backfill...")
        enrich_linkedin_descriptions(cooldown_seconds=0, batch_size=50, max_jobs=None, since_minutes=2880, max_workers=None)
        sys.exit(0)

    if "--probe-all" in sys.argv:
        logger.info("[ats-discovery] Running standalone full-catalog unmapped company probe sweep...")
        total_discovered = 0
        batch_size = 2000
        sweep_batches = 52
        for batch_index in range(sweep_batches):
            found_in_batch = probe_unmapped_companies(40, batch_size)
            total_discovered += found_in_batch
            logger.info(
                f"[ats-discovery] Sweep batch {batch_index + 1}/{sweep_batches}: "
                f"discovered {found_in_batch} (cumulative {total_discovered})"
            )
        logger.info(f"[ats-discovery] Full probe sweep complete. Total discovered: {total_discovered}")
        sys.exit(0)

    selected_platform = None
    for arg_index, arg_value in enumerate(sys.argv):
        if arg_value in ("--platform", "--site") and arg_index + 1 < len(sys.argv):
            selected_platform = sys.argv[arg_index + 1].lower()
            logger.info(f"[orchestrator] Target platform filter active: {selected_platform}")
            break

    run_orchestration(target_platform=selected_platform)
