export const dialogStub = {
  props: ['show', 'title'],
  emits: ['close'],
  template: '<div v-if="show"><slot /><slot name="footer" /></div>'
}
export const selectStub = {
  name: 'Select',
  props: ['modelValue', 'options'],
  emits: ['update:modelValue', 'change'],
  template: `<select :value="String(modelValue)" @change="pick($event.target.value)">
    <option value=""></option>
    <option v-for="o in options" :key="o.value" :value="String(o.value)">{{ o.label }}</option>
  </select>`,
  methods: {
    pick(this: any, value: string) {
      const found = this.options.find((o: { value: unknown }) => String(o.value) === value)
      this.$emit('update:modelValue', found ? found.value : '')
      this.$emit('change')
    }
  }
}
export const stubs = { BaseDialog: dialogStub, Select: selectStub, Pagination: true, LoadingSpinner: true, Icon: true }
export const page = <T>(items: T[]) => ({ items, total: items.length, page: 1, page_size: 20, pages: 1 })
