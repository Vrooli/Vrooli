# Connect Browserbase and limit paid sessions

Device Control opens an isolated browser on this computer by default. Use Browserbase only when you want the browser to run on a remote provider. Local browsing, agent tests and the Chrome extension do not need a Browserbase account.

## Set up a project

1. Open Device Control. Go to **Settings → Compute → Cloud browser** and choose **Open Web Console integrations**. If the link is unavailable, open Web Console on the same computer and choose **Settings → Integrations**.
2. Sign in to Web Console. For a new connection, select **Add API key → Browserbase** if the form is closed. Use a dedicated project and key from [Browserbase settings](https://www.browserbase.com/settings). Give it a unique connection ID such as `cloud-work`. Enter the key only in the Web Console key field. Leave chat, task descriptions and shell history free of secrets.
3. Open that connection under **Accounts** and choose **Allow local Device Control**. This grants the operator of this installation access to that key. Saving the key alone grants no access.
4. Return to Studio and enter the connection ID, the Browserbase project ID and the maximum duration in seconds. Choose **Test and save project**. The test calls [Get a Project](https://docs.browserbase.com/reference/api/get-a-project) and checks the exact project ID. It creates no session. Use **Test connection** to repeat it.

Studio accepts 60 to 3,600 seconds per session. The initial suggestion is 300 seconds. The time limit bounds each reservation. Total charges also depend on your Browserbase plan and how many sessions you approve. Check billing in your provider account before continuing.

## Start one hosted session

Choose **Review paid session**. Check the account and time limit, name the browser, then approve the charge and choose **Start paid session**. The same option appears in **Open a browser → Browser provider** after setup. An agent, a retry of that request or a saved offline target cannot purchase a replacement session.

Browserbase receives the pages and input used in the remote browser. Keep sensitive work in the appropriate local or explicitly shared browser. Device Control starts a fresh session without local cookies or a saved identity. It requests disabled provider recording, session logging and CAPTCHA solving, sets the explicit [session timeout](https://docs.browserbase.com/reference/api/create-a-session) and leaves keep-alive off. Closing a viewer or putting a phone to sleep is not a release confirmation.

## End one paid session

Open **Settings → Compute → Cloud browser**. Under **Open cloud browsers**, check the browser name and time limit. If someone is driving it, release control in Live first. Choose **End session**, check the name again, then confirm. The project and other browsers stay connected. Browserbase handles the release request and confirms final charges.

## Disconnect or change access

- In Studio, **Disconnect Browserbase → End sessions and disconnect** removes the project and asks Browserbase to release its active sessions. If release was not confirmed, check the provider dashboard. An interrupted creation can leave a reservation until its time limit.
- In Web Console, choose **Stop Device Control access** to revoke the local key grant. Device Control checks it on use and during session maintenance. To remove the stored key as well, choose **Remove**. Revoke the original API key in Browserbase if you want to invalidate it everywhere.
- Replacing the key requires a fresh local grant and a new project check. Changing the account, project or time limit closes active hosted sessions. Choose a unique connection ID if multiple accounts on this machine use the same one.
- If a test fails, verify the ID, grant, project, and availability of the private credential store. The Studio and Integration Hub instances must match. A failed test never switches providers.

## Operator-managed installations

The Device Control API also accepts an operator-provided `BROWSERBASE_API_KEY`, `BROWSERBASE_PROJECT_ID` and `DEVICE_CONTROL_BROWSERBASE_MAX_SECONDS`. Supply the key through the deployment's secret mechanism. All three settings must be valid. A partial deployment configuration prevents fallback to a personal connection. A local driver and private operator session are required.

Studio shows this as **Deployment account**. Disconnecting pauses local access, including after a restart. **Test and enable** verifies the deployed project before restoring access. Remove or replace the original secret in the deployment to change its credentials. Each hosted launch still requires approval in Studio.
