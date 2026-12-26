// Does what acceptance_test.go expects with the Firecrawl SDK, and prints what came.
import Firecrawl from "@mendable/firecrawl-js";

const [webb, site] = process.argv.slice(2);
const client = new Firecrawl({ apiUrl: webb, apiKey: "token" });
const out = {};

const page = await client.scrape(site + "/a", { formats: ["markdown", "links"] });
out.scrape = [page.markdown, page.metadata.title, page.metadata.statusCode, page.links];

const found = await client.map(site, { limit: 10 });
out.map = found.links.map((link) => [link.url, link.title]);

const crawl = await client.crawl(site, { limit: 10, scrapeOptions: { formats: ["markdown"] }, pollInterval: 1 });
out.crawl = [crawl.status, crawl.completed, crawl.total, crawl.data.map((d) => d.metadata.sourceURL).sort()];

const running = await client.startCrawl(site + "/slow");
const active = (await client.getActiveCrawls()).crawls;
out.cancel = [active.length, await client.cancelCrawl(running.id), (await client.getCrawlStatus(running.id)).status];

const started = await client.startBatchScrape([site + "/a", site + "/missing"], { options: { formats: ["markdown"] } });
let batch;
while ((batch = await client.getBatchScrapeStatus(started.id)).status === "scraping") {
  await new Promise((resolve) => setTimeout(resolve, 200));
}
const errors = await client.getBatchScrapeErrors(started.id);
out.batch = [batch.status, batch.completed, batch.total, errors.errors.map((e) => e.url)];

try {
  await client.scrape(site + "/missing");
} catch (error) {
  out.failure = [error.status, error.code];
}

console.log(JSON.stringify(out));
