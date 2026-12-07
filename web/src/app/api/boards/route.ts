import { proxyGoAPI } from "@/lib/server/go-api";

export async function GET(request: Request): Promise<Response> {
  return proxyGoAPI(request, "/boards", "GET");
}

export async function POST(request: Request): Promise<Response> {
  return proxyGoAPI(request, "/boards", "POST");
}
