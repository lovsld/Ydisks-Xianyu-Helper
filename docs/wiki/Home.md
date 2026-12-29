# Ydisks Xianyu Helper Wiki

[中文](Home.zh-CN) | English

This Wiki is for operators of the management console. **New here? Follow the step-by-step [Quick Start Guide](Quick-Start-Guide) first.** Otherwise start with [Deployment and Database](Deployment-and-Database) and [Account Management](Account-Management), then configure inventory, products, delivery templates, chat, account tasks, transaction automation, AI, and notifications.

## Recommended launch path

1. Choose a deployment method: Docker Compose or source execution.
2. For Docker Compose, set `POSTGRES_*`, `DATABASE_URL`, `XIANYU_DATA_KEY`, and `XIANYU_ADMIN_PASSWORD`. For other methods, open the management page after starting the service and set the password on the first-run initialization page.
3. Set and back up `XIANYU_DATA_KEY`; the default administrator username is `admin`.
4. Use QR login in Account Management and confirm that the account is enabled and online.
5. Create the content to be delivered in Card Inventory.
6. Sync existing products or publish products from Product Management.
7. Optional: create ordered multi-message templates in Delivery Templates and bind them to paid-delivery or review-gift rules.
8. Confirm sessions and history in Chat. Send a test text or image when needed.
9. Configure automatic reviews and daily listing refresh under Account Management. Add price-change, paid-delivery, review-gift, or review-reminder rules under Automation.
10. Optional: configure a model under System and AI, then enable AI for each account.
11. Create and bind notification channels, then send a test notification.
12. Use a low-value test order to verify card delivery and inventory deduction; when the account enables Automatic Shipping Confirmation, also verify that the platform status changes to shipped before listing real products.

The sidebar footer shows the running version and short commit ID. Source runs normally show `dev`/`unknown`; Docker images show build-injected version and commit information (the commit ID is shown with at most its first 12 characters; a release version such as `1.2.3` is displayed as `v1.2.3`).

The management UI adapts to phones: below the desktop breakpoint a bottom bar offers Dashboard, Chat, Accounts, Orders and More (a drawer with the remaining pages), Online Chat shows one pane at a time, and each order is a card. See the [Quick Start Guide](Quick-Start-Guide).

The management UI supports light and dark themes. The theme button above the collapse button at the bottom of the sidebar (in the “More” drawer on mobile) cycles through Follow system, Light and Dark; the choice is remembered per browser, and Follow system changes live with the operating system. The brand blue is identical in both themes, and large background surfaces in dark mode are neutral gray.

## Read these pages first

- [Quick Start Guide](Quick-Start-Guide) — step-by-step for beginners, from installation to the first automatic delivery
- [Deployment and Database](Deployment-and-Database)
- [Dashboard](Dashboard)
- [Account Management](Account-Management)
- [Card Inventory](Card-Inventory)
- [Product Management](Product-Management) (sidebar entry: “商品列表”, Product List)
- [Orders](Orders)
- [Delivery Templates](Delivery-Templates)
- [Automated Delivery and Replies](Automated-Delivery-and-Replies) (sidebar entry: “自动化规则”, Automation Rules)
- [Chat and Account Automation](Chat-and-Account-Automation)
- [Bulk Listing](Bulk-Listing)
- [AI, Notifications and Operations](AI-Notifications-and-Operations) (sidebar entry: “通知设置”, Notification Settings)
- [System and AI](System-and-AI)
- [Accounts, Inventory and Products](Accounts-Inventory-and-Products) (pre-launch overview)
- [Resource Library](Resource-Library)
- [Sales Statistics](Sales-Statistics)
- [Runtime Logs](Runtime-Logs) (admin)
- [Bargain Orders and Delivery Flow](Bargain-Orders-and-Delivery-Flow)
- [Request Pacing and Risk Control](Request-Pacing-and-Risk-Control)
- [Notification Events](Notification-Events)
- [Admin API](Admin-API)
- [Configuration Reference](Configuration-Reference) (flags and environment variables)
- [FAQ](FAQ)
- [Risk-Control Troubleshooting](Risk-Control-Troubleshooting) — Cookie flagged by Xianyu? Start here.

## Essential security rules

- Never commit `.env`, database backups, Cookies, API keys, or notification Webhook URLs.
- `XIANYU_DATA_KEY` encrypts Cookies, passwords, AI/SMTP settings, and notification credentials. Changing it makes existing encrypted data unreadable. Back it up offline together with the database.
- Test automation with test products, test cards, and low-value orders first. When inventory is empty, an account is offline, or risk controls are triggered, do not assume delivery completed.
- This is an unofficial tool. Make sure your use complies with platform rules, local law, and the authorization scope of the account and data.

## GitHub Wiki synchronization

The Markdown files in `docs/wiki/` are the single source of truth. English pages use the default filenames and Chinese pages use the `.zh-CN` suffix; `_Sidebar.md` is the Wiki navigation. Changes on `main` are mirrored to the GitHub Wiki by `.github/workflows/sync-wiki.yml`, and the workflow can also be run manually from GitHub Actions. Keeping the source in the repository makes it reviewable in Pull Requests and version-controlled; direct editing in the GitHub Wiki repository is discouraged.
