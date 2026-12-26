"""Does what acceptance_test.go expects with the Firecrawl SDK, and prints what came."""

import json
import sys
import time

from firecrawl import Firecrawl

webb, site = sys.argv[1], sys.argv[2]
client = Firecrawl(api_url=webb, api_key="token")
out = {}

page = client.scrape(site + "/a", formats=["markdown", "links"])
out["scrape"] = [page.markdown, page.metadata.title, page.metadata.status_code, page.links]

found = client.map(site, limit=10)
out["map"] = [[link.url, link.title] for link in found.links]

crawl = client.crawl(site, limit=10, scrape_options={"formats": ["markdown"]}, poll_interval=1)
out["crawl"] = [crawl.status, crawl.completed, crawl.total, sorted(d.metadata.source_url for d in crawl.data)]

running = client.start_crawl(site + "/slow")
active = client.get_active_crawls().crawls
out["cancel"] = [len(active), client.cancel_crawl(running.id), client.get_crawl_status(running.id).status]

started = client.start_batch_scrape([site + "/a", site + "/missing"], formats=["markdown"])
while (batch := client.get_batch_scrape_status(started.id)).status == "scraping":
    time.sleep(0.2)
errors = client.get_batch_scrape_errors(started.id)
out["batch"] = [batch.status, batch.completed, batch.total, [e.url for e in errors.errors]]

try:
    client.scrape(site + "/missing")
except Exception as error:
    out["failure"] = [error.status_code, error.code]

print(json.dumps(out))
