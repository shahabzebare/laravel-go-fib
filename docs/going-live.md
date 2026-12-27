# Go live

1. Ask FIB for production credentials. The ones for the stage server are separate. Put them in `FIB_CLIENT_ID` and `FIB_CLIENT_SECRET`, and the ones for the login in `FIB_SSO_CLIENT_ID` and `FIB_SSO_CLIENT_SECRET`.
2. Set `FIB_ENVIRONMENT=production`, and remove `FIB_BASE_URL` and `FIB_CALLBACK_URL` if you set them while developing.
3. Set `APP_URL` to your public address, with https.
4. If you send payouts, ask FIB if your production credentials allow them.
5. Run `fib:check` on the server. It should show `Environment: production` and `Server: https://fib.prod.fib.iq`.
