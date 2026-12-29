export async function openReader(page, number) {
  await page.getByRole('button', { name: `收藏夹 ${number}`, exact: true }).click();
  await page.getByRole('button', { name: '查看示例讲义' }).click();
  await page.locator('#chapter-noteshelf button[aria-haspopup=dialog]').first().click();
  await page.locator('#binder-view[open] .chapter-leaf:not([inert])').waitFor();
}
