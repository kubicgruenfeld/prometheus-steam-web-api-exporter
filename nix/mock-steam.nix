# Serves the client test fixtures in place of the Steam APIs on port 8080
# of the address given as the first argument. Web API calls need the key
# "test-key".
pkgs:
let
  fixtures = ../internal/steam/testdata;
in
pkgs.writers.writePython3 "mock-steam" { flakeIgnore = [ "E501" ]; } ''
  import http.server
  import sys

  ROUTES = {
      "/ISteamUser/GetPlayerSummaries/v2/": "player_summaries.json",
      "/IPlayerService/GetOwnedGames/v1/": "owned_games.json",
      "/IPlayerService/GetSteamLevel/v1/": "steam_level.json",
      "/api/appdetails": "appdetails.json",
  }


  class Handler(http.server.BaseHTTPRequestHandler):
      def do_GET(self):
          name = ROUTES.get(self.path.split("?")[0])
          store = self.path.startswith("/api/")
          if name is None or not store and self.headers.get("x-webapi-key") != "test-key":
              self.send_error(403)
              return
          with open("${fixtures}/" + name, "rb") as f:
              body = f.read()
          self.send_response(200)
          self.send_header("Content-Type", "application/json")
          self.end_headers()
          self.wfile.write(body)


  http.server.HTTPServer((sys.argv[1], 8080), Handler).serve_forever()
''
