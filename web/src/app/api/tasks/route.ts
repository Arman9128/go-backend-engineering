import { proxyGoAPI } from "@/lib/server/go-api";

export async function GET(request: Request): Promise<Response> {
  const searchParams = new URL(request.url).search;
  const path = `/tasks${searchParams}`;

  return proxyGoAPI(request, path, "GET");
}


export async function POST(request: Request): Promise<Response> {
  return proxyGoAPI(request, "/tasks", "POST");
}
