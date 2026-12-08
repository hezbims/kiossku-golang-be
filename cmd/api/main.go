package main

// main is the composition root of the API. It is responsible for:
//
//  1. Loading configuration (internal/platform/config).
//  2. Opening the database and ent client (internal/platform/database).
//  3. Building the HTTP server and router (internal/platform/httpserver).
//  4. Registering feature routes (internal/auth, internal/product).
//  5. Running the server and shutting it down gracefully.
//
// Wiring is implemented in the next step.
func main() {
}
