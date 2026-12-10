import { proxyGoAPI } from "@/lib/server/go-api";

export async function GET(request: Request): Promise<Response> {
  // limit and offset ask for one page; without them every board is listed.
  const search = new URL(request.url).search;
  return proxyGoAPI(request, `/boards${search}`, "GET");
}

export async function POST(request: Request): Promise<Response> {
  return proxyGoAPI(request, "/boards", "POST");
}
