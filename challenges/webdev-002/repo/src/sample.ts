import type { WorkbookData } from "./engine/workbook";

/** The workbook a first-time visitor starts with. */
export const SAMPLE_WORKBOOK: WorkbookData = {
  version: 1,
  sheets: [
    {
      name: "Income",
      cells: {
        A1: "Source",
        B1: "Monthly",
        A2: "Salary",
        B2: "3850",
        A3: "Freelance",
        B3: "420",
        A4: "Interest",
        B4: "12.5",
        A6: "Total",
        B6: "=SUM(B2:B5)",
      },
    },
    {
      name: "Expenses",
      cells: {
        A1: "Item",
        B1: "Monthly",
        C1: "Share",
        A2: "Rent",
        B2: "1450",
        A3: "Groceries",
        B3: "520",
        A4: "Transport",
        B4: "135",
        A5: "Utilities",
        B5: "180",
        A6: "Fun",
        B6: "240",
        A8: "Total",
        B8: "=SUM(B2:B7)",
        C2: "=ROUND(B2/$B$8,3)",
        C3: "=ROUND(B3/$B$8,3)",
        C4: "=ROUND(B4/$B$8,3)",
        C5: "=ROUND(B5/$B$8,3)",
        C6: "=ROUND(B6/$B$8,3)",
      },
    },
    {
      name: "Summary",
      cells: {
        A1: "Income",
        B1: "=Income!B6",
        A2: "Expenses",
        B2: "=Expenses!B8",
        A3: "Left over",
        B3: "=B1-B2",
        A4: "Savings rate",
        B4: '=IF(B1>0,ROUND(B3/B1,3),"")',
        A6: "Big items",
        B6: '=COUNTIF(Expenses!B2:B7,">200")',
      },
    },
  ],
};
