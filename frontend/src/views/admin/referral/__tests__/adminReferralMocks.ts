export const stubs = {
  AppLayout: { template: '<div><slot /></div>' },
  Pagination: true,
  LoadingSpinner: true,
  Icon: true,
  BaseDialog: {
    props: ['show', 'title'],
    template: '<div v-if="show" data-testid="dialog"><slot /><slot name="footer" /></div>',
  },
}

export const page = (items: unknown[]) => ({ items, total: items.length, page: 1, page_size: 20, pages: 1 })
