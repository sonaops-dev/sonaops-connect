# Publish and call your first API

**English** · [简体中文](../zh-CN/guides/getting-started.md)

Start the [local preview](../../README.md) and sign in as the initial administrator. This exercise publishes a read-only inventory endpoint and hides the provider’s internal cost.

## Prepare a test service

Use a separate test host reachable from Gateway on a trusted network. In an empty temporary directory run the following with Python 3. Replace `TEST_IP` with that host’s private interface address. Limit inbound port 8080 to the test network. The preview does not include this service.

```sh
TEST_IP=192.0.2.10
printf '%s\n' '{"quantity":7,"cost":12}' > stock.json
python3 -m http.server 8080 --bind "$TEST_IP"
```

Keep the process running. Verify `GET /stock.json` returns the sample from another terminal. Loopback, platform bridges and data service addresses are blocked. Use synthetic data throughout.

## Configure the console

1. Create product **Inventory** and API group **Stock**. Register a service owned by Inventory with one primary HTTP node at the test address on port 8080. For this isolated example choose `none` for both authentication and caller identity. Test the connection and apply the service revision.
2. Add an API to Stock. Choose GET and enter `stock` as the business path. The console previews `GET /api/v1/stock`. Set the service request to `GET /stock.json`. Select no request body and a JSON response.
3. Declare numeric `quantity` and `cost` fields on the successful service response. Map only `quantity` into the public result. Run a sample test with the JSON above. Verify the projected value is 7 and `cost` is absent.
4. Submit the tested change set for review. Have an authorized reviewer approve it, publish and wait for `effective`. Create a developer and grant the published API.

## Verify access

Sign in to the portal as the developer. Create an application, select Stock’s API and issue a credential. Follow the [token and request example](developer-guide.md) with the preview URL. Confirm that the response exposes the quantity alone. Match the request ID in the logs. Remove the grant and repeat the call with a still-valid token to verify access is denied.

Stop the test server with Ctrl+C. Revoke the test credential and stop the preview with `./scripts/preview.sh stop`. The preview keeps its data.
