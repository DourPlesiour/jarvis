# Jarvis Finance — guide

Finance (new in Jarvis 1.1.0) keeps your **personal** and **business** money in one place, in **BDT (৳), USD ($) and AUD (A$)**: accounts and wallets, income, expenses, transfers, invoices, bills, recurring items, budgets, reports and backups. Everything works offline. The internet is used only to look up exchange rates.

Open it from the sidebar: **Finance**.

---

## 1. First steps

1. **Pick a ledger.** The switch at the top right selects **Personal**, **Business** or **Both**. Both shows both together, read-only. Personal and business records never mix unless you choose Both.
2. **Add your accounts.** Go to **Accounts › Add account**: cash, bank accounts, bKash, Nagad, Rocket, PayPal, Wise, Payoneer, cards… Each account has one currency and an opening balance on a date.
3. **Fill in your business details.** Go to **Settings & backup › Your business**: name, address, email, phone, tax/BIN number and logo. These print on invoices.
4. **Check the reporting currencies.** Go to **Settings & backup › Reporting currencies**. The defaults are Personal = BDT and Business = USD.

## 2. Everyday tasks

| To… | Do this |
|---|---|
| Record money you received | **Income** (top right) |
| Record money you spent | **Expense** |
| Move money between your own accounts | **Accounts › Transfer** |
| Bill a client | **Invoice** |
| Record a client's payment | **Record payment**, or **Record payment** inside the invoice |
| Note a bill you must pay later | **Bills › Add bill**, then **Record payment** when you pay |
| Repeat something every month | **Recurring & budgets › New recurring item** |
| See how you're doing | **Overview** and **Reports** |

**Foreign currency.** You can record an amount in any of the three currencies, from any account. If the account holds a different currency (for example a $20 subscription paid from a BDT bank account), Jarvis asks how much actually left the account. Leave that empty to use today's rate, or type the figure from your statement.

**Duplicate protection.** If you save something identical to an existing entry (same account, date, amount and title), Jarvis asks before saving it again. If you add income from a customer who has an unpaid invoice for exactly that amount, Jarvis suggests recording it against the invoice so it isn't counted twice. Double-clicking Save can never create two entries.

**Receipts.** Open any transaction, bill or invoice and choose **Attach receipt or PDF** (images or PDF, up to 25 MB). Files are checked by their content and stored in `%LOCALAPPDATA%\Jarvis\Finance\Attachments`.

**Deleting.** Deleted entries go to **Trash** (in **Settings & backup**) and can be restored. Emptying Trash asks you to type DELETE.

### Sharing between Personal and Business

- **Paid with the other side's account?** Add the entry where it belongs and pick any account. The money leaves the right account, and Jarvis notes that one side owes the other.
- **Only part of it is business?** Choose *Share with* when adding, or **Split** on the entry later. **Join parts** undoes it.
- **In the wrong ledger?** Open it and press **Move**, or tick several entries in the list and move them together.
- **Settle up** on the overview records the payment back. It is a transfer, so it never counts as income or an expense.

## 3. Invoices

- **Numbering** is automatic (`INV-0001`, `INV-0002`, …). Numbers are never reused, even if you delete a draft. You can change the prefix and the next number in Settings.
- **Lines** have a quantity (up to 3 decimals), a unit price and an optional discount %. Each invoice can also have an overall discount (percent or fixed) and a tax/VAT line. Totals are calculated as you type, by the same code that saves the invoice.
- **Statuses:** *Draft* → *Sent* (when you click **Mark as sent**) → *Partially paid* → *Paid*. An unpaid invoice past its due date shows *Overdue*. *Cancelled* keeps the invoice on record but stops it counting as money owed to you.
- **Payments:** **Record payment** creates one income entry linked to the invoice. Partial and multiple payments are fine. Jarvis refuses a payment larger than what's outstanding. If the money arrived in an account with a different currency (for example a USD invoice paid into a BDT bank account), enter what actually arrived.
- **Issued invoices are protected.** Changing a sent invoice saves a **revision** with your reason, and the previous version stays visible under *Revision history*. The total can't drop below what has already been paid. Drafts can be edited or deleted freely.
- **PDF:** use **Download PDF**, or **Open / Print** to open it in your PDF viewer and print from there. PDFs are generated inside Jarvis, so this works offline. Saved copies go to `Documents\Jarvis Finance\Invoices`.
- **Duplicate** copies an invoice into a new draft dated today.

> **Bangla text in PDFs:** the PDF engine can't yet join Bengali vowel signs, so Bangla words look broken on invoices. Use English (or transliteration) for names and descriptions. Amounts in Taka (৳) print correctly. The invoice editor warns you when it sees Bangla text.

## 4. Exchange rates

- Rates are fetched automatically every 6 hours when you're online, from **open.er-api.com**, with a second free service as backup. **Settings & backup › Exchange rates › Refresh now** fetches them immediately.
- **Every entry freezes the rates of the moment it was recorded.** Later rate changes, manual overrides or switching the reporting currency never change past figures. Editing an entry keeps its original rates unless you type new ones.
- **Offline:** Jarvis keeps using the last saved rates and says so ("cached") wherever a conversion uses them. You can always record transactions. If no rate has ever been downloaded, same-currency entries still work, and foreign entries ask for the amount in the account's currency.
- **Manual rates:** you can enter your own rates, for example your bank's, in Settings. Entries recorded while no rate existed can be given rates later with **Fix**, and entries that already have rates are never touched.

## 5. How the numbers work (accounting basis)

Jarvis uses a **cash-basis transaction ledger**, the right fit for a freelancer or small business. It is not full double-entry bookkeeping.

| Concept | How Jarvis treats it |
|---|---|
| Income | Counted when money is received, including invoice payments. Issuing an invoice is **not** income. |
| Expenses | Counted when money is paid, including transfer fees. Recording a bill is **not** an expense until you pay it. |
| Receivables | Unpaid balance of issued invoices ("Owed to you"). Not cash. |
| Payables | Unpaid bills ("You owe"). |
| Transfers | Move money between your accounts. **Never** income or expense, even between Personal and Business. |
| Account balance | Opening balance + money in − money out, always recalculated from the entries, so it can't drift. |
| Net result | Income − expenses for a period. This is a cash result, **not** formal accrual-basis profit. |
| Realised exchange difference | Shown separately and not in income or expenses. For a currency transfer: value received minus value sent. For a foreign invoice payment: its value on the day it was received minus its value at the invoice's issue rate. |
| Unrealised difference | Foreign money you hold or are owed, valued today versus when it was recorded. It's only a valuation (Currency Exposure report). |

**Limitations of this model:** there's no balance sheet, depreciation, accruals, inventory or tax filing. If you need statutory accounts, export the reports to Excel for your accountant.

## 6. Reports

**Reports** has 11 reports: Income Statement (P&L, cash basis), Income, Expenses, Cash Flow (per account), Account Balances, Monthly Summary, Annual Summary, Customer Receivables (with ageing), Outstanding Invoices, Currency Exposure and Budget Performance. Each one can be filtered by date and currency and downloaded as **PDF**, **Excel (.xlsx)** or **CSV**. The transaction list can be exported the same way.

## 7. Recurring items and budgets

- **Recurring:** daily, weekly, monthly, yearly or every N days. Choose **Remind me**: it shows under *Upcoming & due*, and you click **Record** (handy when the amount varies) or **Skip**. Or choose **Record automatically**: it's recorded on the due date. Each date is recorded **at most once**. If Jarvis was closed on the day, it catches up exactly once and notifies you. Dates before you created the item are not back-filled. Deleting a recorded entry skips that date for good.
- **Budgets:** a monthly (or custom-dates) limit for one category or all expenses. Jarvis warns at the percentage you choose (default 80%) and when you go over.

## 8. Security, backup and restore

- **Finance PIN** (optional, in **Settings & backup › Security**): hides Finance, including its results in Ctrl+K search, from anyone else using Jarvis on your PC. It also locks after inactivity. When you set the PIN, Jarvis shows a one-time **recovery code**; keep it safe. The PIN is an access gate, not encryption: the data is protected by your Windows account like the rest of Jarvis.
- **Automatic backups** run daily by default and keep the last 14, in `Documents\Jarvis Backups\Finance`. You can choose another folder, for example one synced to OneDrive. Each backup holds a finance-only database, your receipts and a SHA-256 checksum per file. It is written under a temporary name and appears only after it has been verified.
- **Restore** replaces all Finance data with a backup's contents. Jarvis first backs up what you have now, and the replacement is all-or-nothing. Other Jarvis modules are not affected.
- **Export Finance database** saves a standalone SQLite `.db` with only the finance data.
- **Audit history** records every create, edit, delete, restore, revision and settings change.
- **Where data lives:** finance records are in Jarvis's database (`%LOCALAPPDATA%\Jarvis\jarvis.db`), which has daily snapshots, integrity checks and a copy made before every upgrade. Nothing is stored in the program folder, so updates and reinstalls never touch it.

## 9. Pro tools (optional)

Off until you turn them on: **Settings & backup › Pro tools**. They add a **Pro** tab and change nothing in your records, so you can turn them off again at any time.

- **Profit:** revenue less direct costs (CM1), less costs per order such as fees and shipping (CM2), less marketing (CM3), then what is left after fixed costs. You choose which category counts where. *What if?* shows the effect of a price, volume or cost change. Break-even shows how much you must sell.
- **ROI:** return on a purchase, on ads (ROAS and cost per customer), the value of a customer, and whether a project is worth it (NPV and IRR).
- **Book check:** looks for things worth a second look, such as possible duplicates and missing categories. It helps you keep tidy books; it isn't an official audit.
- **Loans:** the plan for weekly, two-weekly or monthly payments, and the real yearly cost of flat-rate and reducing-rate loans.
- **Economics:** price elasticity, inflation and growth with interest.

These are calculations, not financial advice.
