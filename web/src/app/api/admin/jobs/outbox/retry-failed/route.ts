import { proxyGoAPI } from "@/lib/server/go-api";

export async function POST(request: Request): Promise<Response> {
  return proxyGoAPI(request, "/admin/jobs/outbox/retry-failed", "POST");
}
