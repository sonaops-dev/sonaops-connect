// These workflows intentionally leave the debugger or select a different API.
// Other unexpected native dialogs remain test failures.
export function acceptDebugConfirmations(page, errors) {
  const expected = new Set([
    'Leave the debugger? Your request, token and response will be cleared.',
    'Leave the debugger? The current request will be stopped in this browser, but the server may continue processing it.',
    'Choose another API? The current request and response will be cleared.',
  ])
  page.on('dialog', (dialog) => {
    if (dialog.type() === 'confirm' && expected.has(dialog.message())) return dialog.accept()
    errors.push('Unexpected browser dialog: ' + dialog.message())
    return dialog.dismiss()
  })
}
