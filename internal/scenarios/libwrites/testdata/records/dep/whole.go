package dep

// Each type here is looked at in one way by one test. Its private field has a
// name of its own, since types with the same fields count as one.

type ByConvert struct{ byConvert int }

func (v *ByConvert) Inc() { v.byConvert++ }

// Look only reads.
func (v *ByConvert) Look() int { return v.byConvert }

type ByAssign struct{ byAssign int }

func (v *ByAssign) Inc() { v.byAssign++ }

type ByReturn struct{ byReturn int }

func (v *ByReturn) Inc() { v.byReturn++ }

type ByField struct{ byField int }

func (v *ByField) Inc() { v.byField++ }

type ByElement struct{ byElement int }

func (v *ByElement) Inc() { v.byElement++ }

type ByKey struct{ byKey int }

func (v *ByKey) Inc() { v.byKey++ }

type ByChannel struct{ byChannel int }

func (v *ByChannel) Inc() { v.byChannel++ }

type ByParam struct{ byParam int }

func (v *ByParam) Inc() { v.byParam++ }

type BySwitch struct{ bySwitch int }

func (v *BySwitch) Inc() { v.bySwitch++ }

type ByPanic struct{ byPanic int }

func (v *ByPanic) Inc() { v.byPanic++ }

type ByPrint struct{ byPrint int }

func (v *ByPrint) Inc() { v.byPrint++ }

type ByDeep struct{ byDeep int }

func (v *ByDeep) Inc() { v.byDeep++ }

type ByArray struct{ byArray int }

func (v *ByArray) Inc() { v.byArray++ }
