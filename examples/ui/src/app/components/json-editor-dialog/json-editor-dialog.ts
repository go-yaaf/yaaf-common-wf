import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  input,
  output,
  signal,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { ButtonModule } from 'primeng/button';
import { DialogModule } from 'primeng/dialog';
import { InputTextModule } from 'primeng/inputtext';
import { MessageModule } from 'primeng/message';
import { SelectModule } from 'primeng/select';
import { SelectButtonModule } from 'primeng/selectbutton';
import { TagModule } from 'primeng/tag';
import { TextareaModule } from 'primeng/textarea';
import { ToggleSwitchModule } from 'primeng/toggleswitch';
import { TooltipModule } from 'primeng/tooltip';

export type JsonValueType = 'object' | 'array' | 'string' | 'number' | 'boolean' | 'null';

export interface JsonTreeNode {
  uid: string;
  key: string;
  type: JsonValueType;
  strVal: string;
  numText: string;
  boolVal: boolean;
  boolText: string;
  exprText: string;
  expanded: boolean;
  children: JsonTreeNode[];
}

export interface VisibleJsonRow {
  node: JsonTreeNode;
  depth: number;
  parent: JsonTreeNode | null;
  indexInParent: number;
  siblingCount: number;
  isArrayItem: boolean;
  isRoot: boolean;
  hasKeyIssue: boolean;
  hasValueIssue: boolean;
}

@Component({
  selector: 'app-json-editor-dialog',
  imports: [
    FormsModule,
    DialogModule,
    ButtonModule,
    InputTextModule,
    TextareaModule,
    SelectModule,
    SelectButtonModule,
    ToggleSwitchModule,
    TagModule,
    MessageModule,
    TooltipModule,
  ],
  templateUrl: './json-editor-dialog.html',
  styleUrl: './json-editor-dialog.css',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class JsonEditorDialogComponent {
  private static readonly TEMPLATE_EXPR_RE = /^\{\{\s*[^{}\s]+\s*\}\}$/;
  private static readonly INLINE_TEMPLATE_RE = /^\{\{\s*[^{}\s]+\s*\}\}/;
  private static readonly JSON_NUMBER_RE = /^-?(?:0|[1-9]\d*)(?:\.\d+)?(?:[eE][+-]?\d+)?$/;

  readonly visible = input<boolean>(false);
  readonly title = input<string>('JSON Editor');
  readonly jsonText = input<string>('{}');
  readonly rootObjectOnly = input<boolean>(false);
  readonly allowUnquotedTemplates = input<boolean>(false);

  readonly visibleChange = output<boolean>();
  readonly save = output<string>();

  protected readonly mode = signal<'tree' | 'raw'>('tree');
  protected readonly modeOptions = [
    { label: 'Tree View', value: 'tree' as const },
    { label: 'Raw JSON', value: 'raw' as const },
  ];

  protected readonly typeOptions: { label: string; value: JsonValueType }[] = [
    { label: 'Object { }', value: 'object' },
    { label: 'Array [ ]', value: 'array' },
    { label: 'String', value: 'string' },
    { label: 'Number', value: 'number' },
    { label: 'Boolean', value: 'boolean' },
    { label: 'Null', value: 'null' },
  ];

  protected readonly rootTypeOptions = computed(() =>
    this.rootObjectOnly()
      ? this.typeOptions.filter((o) => o.value === 'object')
      : this.typeOptions,
  );

  private uidSeq = 0;
  private wasVisible = false;

  protected readonly rootNode = signal<JsonTreeNode>(this.createNode('root', 'object'));
  protected readonly treeVersion = signal<number>(0);
  protected readonly rawText = signal<string>('{}');
  protected readonly errorMessage = signal<string | null>(null);

  protected readonly visibleRows = computed<VisibleJsonRow[]>(() => {
    this.treeVersion();
    const root = this.rootNode();
    const rows: VisibleJsonRow[] = [];

    const visit = (
      node: JsonTreeNode,
      depth: number,
      parent: JsonTreeNode | null,
      indexInParent: number,
      siblingCount: number,
      isArrayItem: boolean,
      hasKeyIssue: boolean,
    ): void => {
      const isRoot = parent === null;
      rows.push({
        node,
        depth,
        parent,
        indexInParent,
        siblingCount,
        isArrayItem,
        isRoot,
        hasKeyIssue,
        hasValueIssue: !this.isNodeValueValid(node, isRoot),
      });

      if (
        (node.type !== 'object' && node.type !== 'array') ||
        !node.expanded ||
        this.isTemplateExpr(node.exprText)
      ) {
        return;
      }

      const keyCounts = new Map<string, number>();
      if (node.type === 'object') {
        for (const child of node.children) {
          const trimmed = child.key.trim();
          keyCounts.set(trimmed, (keyCounts.get(trimmed) ?? 0) + 1);
        }
      }

      const len = node.children.length;
      for (let i = 0; i < len; i++) {
        const child = node.children[i];
        const trimmed = child.key.trim();
        const childKeyIssue =
          node.type === 'object' && (!trimmed || (keyCounts.get(trimmed) ?? 0) > 1);
        visit(
          child,
          depth + 1,
          node,
          i,
          len,
          node.type === 'array',
          childKeyIssue,
        );
      }
    };

    visit(root, 0, null, 0, 1, false, false);
    return rows;
  });

  constructor() {
    effect(() => {
      const isVis = this.visible();
      if (isVis && !this.wasVisible) {
        this.wasVisible = true;
        this.initFromInput();
      } else if (!isVis && this.wasVisible) {
        this.wasVisible = false;
      }
    });
  }

  protected isTemplateExpr(val: string): boolean {
    return JsonEditorDialogComponent.TEMPLATE_EXPR_RE.test((val ?? '').trim());
  }

  private initFromInput(): void {
    const raw = this.jsonText() ?? '';
    const trimmed = raw.trim();
    if (!trimmed) {
      this.rootNode.set(this.valueToTree({}, 'root'));
      this.rawText.set('{}');
      this.errorMessage.set(null);
      this.mode.set('tree');
      this.bumpTree();
      return;
    }

    try {
      const { parsed, tplSentinel } = this.parseInputJson(trimmed);
      if (this.rootObjectOnly() && !this.isPlainObject(parsed)) {
        this.rawText.set(raw);
        this.rootNode.set(this.valueToTree({}, 'root'));
        this.mode.set('raw');
        this.errorMessage.set('Root value must be a JSON object ({ ... }).');
        this.bumpTree();
        return;
      }

      const tree = this.valueToTree(parsed, 'root', 0, tplSentinel);
      this.rootNode.set(tree);
      this.rawText.set(this.serializeTree(tree));
      this.errorMessage.set(null);
      this.mode.set('tree');
      this.bumpTree();
    } catch (e) {
      this.rawText.set(raw);
      this.rootNode.set(this.valueToTree({}, 'root'));
      this.mode.set('raw');
      this.errorMessage.set(
        `Invalid JSON: ${e instanceof Error ? e.message : String(e)}`,
      );
      this.bumpTree();
    }
  }

  private parseInputJson(raw: string): { parsed: unknown; tplSentinel: string } {
    if (!this.allowUnquotedTemplates()) {
      return { parsed: JSON.parse(raw), tplSentinel: '' };
    }

    const tplSentinel = `__yaafTpl_${Math.random().toString(36).slice(2)}`;
    let out = '';
    let inString = false;
    let escaped = false;

    for (let i = 0; i < raw.length; ) {
      const ch = raw[i];
      if (inString) {
        out += ch;
        if (escaped) {
          escaped = false;
        } else if (ch === '\\') {
          escaped = true;
        } else if (ch === '"') {
          inString = false;
        }
        i += 1;
        continue;
      }

      if (ch === '"') {
        inString = true;
        out += ch;
        i += 1;
        continue;
      }

      if (ch === '{' && raw[i + 1] === '{') {
        const match = JsonEditorDialogComponent.INLINE_TEMPLATE_RE.exec(raw.slice(i));
        if (match) {
          out += `{"${tplSentinel}":${JSON.stringify(match[0])}}`;
          i += match[0].length;
          continue;
        }
      }

      out += ch;
      i += 1;
    }

    return { parsed: JSON.parse(out), tplSentinel };
  }

  private inferTemplateType(key: string): JsonValueType {
    const k = key.trim();
    if (
      /^(items|list|tags|ids|rows|elements|orders|users|products|lines|entries|headers|events|errors|results)$/i.test(
        k,
      ) ||
      /(List|Items|Array)$/i.test(k)
    ) {
      return 'array';
    }
    if (/^(is|has|can|should|use|enable|active|approved|ok|enabled|disabled|valid|success)/i.test(k)) {
      return 'boolean';
    }
    return 'number';
  }

  private nextUid(): string {
    this.uidSeq += 1;
    return `jn-${this.uidSeq}`;
  }

  private createNode(key: string, type: JsonValueType): JsonTreeNode {
    return {
      uid: this.nextUid(),
      key,
      type,
      strVal: '',
      numText: '0',
      boolVal: false,
      boolText: 'false',
      exprText: '',
      expanded: true,
      children: [],
    };
  }

  private valueToTree(val: unknown, key: string, depth = 0, tplSentinel = ''): JsonTreeNode {
    if (val === null || val === undefined) {
      return this.createNode(key, 'null');
    }
    if (tplSentinel && this.isPlainObject(val)) {
      const entries = Object.entries(val);
      if (entries.length === 1 && entries[0][0] === tplSentinel && typeof entries[0][1] === 'string') {
        const expr = entries[0][1];
        const inferred = this.inferTemplateType(key);
        const node = this.createNode(key, inferred);
        node.expanded = false;
        if (inferred === 'number') node.numText = expr;
        else if (inferred === 'boolean') node.boolText = expr;
        else node.exprText = expr;
        return node;
      }
    }
    if (Array.isArray(val)) {
      return {
        uid: this.nextUid(),
        key,
        type: 'array',
        strVal: '',
        numText: '0',
        boolVal: false,
        boolText: 'false',
        exprText: '',
        expanded: depth < 3,
        children: val.map((item, idx) => this.valueToTree(item, String(idx), depth + 1, tplSentinel)),
      };
    }
    if (typeof val === 'object') {
      return {
        uid: this.nextUid(),
        key,
        type: 'object',
        strVal: '',
        numText: '0',
        boolVal: false,
        boolText: 'false',
        exprText: '',
        expanded: depth < 3,
        children: Object.entries(val as Record<string, unknown>).map(([k, v]) =>
          this.valueToTree(v, k, depth + 1, tplSentinel),
        ),
      };
    }
    if (typeof val === 'boolean') {
      return {
        uid: this.nextUid(),
        key,
        type: 'boolean',
        strVal: '',
        numText: '0',
        boolVal: val,
        boolText: val ? 'true' : 'false',
        exprText: '',
        expanded: false,
        children: [],
      };
    }
    if (typeof val === 'number') {
      return {
        uid: this.nextUid(),
        key,
        type: 'number',
        strVal: '',
        numText: Number.isFinite(val) ? String(val) : '0',
        boolVal: false,
        boolText: 'false',
        exprText: '',
        expanded: false,
        children: [],
      };
    }
    return {
      uid: this.nextUid(),
      key,
      type: 'string',
      strVal: String(val),
      numText: '0',
      boolVal: false,
      boolText: 'false',
      exprText: '',
      expanded: false,
      children: [],
    };
  }

  private serializeTree(node: JsonTreeNode, indent = 0): string {
    const formatTemplate = (expr: string): string => {
      const t = expr.trim();
      return this.allowUnquotedTemplates() ? t : JSON.stringify(t);
    };

    switch (node.type) {
      case 'string':
        return JSON.stringify(node.strVal);
      case 'number': {
        const t = node.numText.trim();
        if (this.isTemplateExpr(t)) {
          return formatTemplate(t);
        }
        return String(Number(t));
      }
      case 'boolean': {
        const t = node.boolText.trim();
        if (this.isTemplateExpr(t)) {
          return formatTemplate(t);
        }
        return t === 'true' ? 'true' : 'false';
      }
      case 'null': {
        const t = node.exprText.trim();
        if (this.isTemplateExpr(t)) {
          return formatTemplate(t);
        }
        return 'null';
      }
      case 'array': {
        if (node.children.length === 0) {
          const t = node.exprText.trim();
          if (this.isTemplateExpr(t)) {
            return formatTemplate(t);
          }
          return '[]';
        }
        const pad = ' '.repeat(indent + 2);
        const closePad = ' '.repeat(indent);
        const items = node.children.map((c) => `${pad}${this.serializeTree(c, indent + 2)}`);
        return `[\n${items.join(',\n')}\n${closePad}]`;
      }
      case 'object': {
        if (node.children.length === 0) {
          const t = node.exprText.trim();
          if (this.isTemplateExpr(t)) {
            return formatTemplate(t);
          }
          return '{}';
        }
        const pad = ' '.repeat(indent + 2);
        const closePad = ' '.repeat(indent);
        const entries = node.children.map(
          (c) => `${pad}${JSON.stringify(c.key.trim())}: ${this.serializeTree(c, indent + 2)}`,
        );
        return `{\n${entries.join(',\n')}\n${closePad}}`;
      }
    }
  }

  private isNodeValueValid(node: JsonTreeNode, isRoot: boolean): boolean {
    switch (node.type) {
      case 'string':
        return true;
      case 'number': {
        const t = node.numText.trim();
        return t !== '' && (JsonEditorDialogComponent.JSON_NUMBER_RE.test(t) || this.isTemplateExpr(t));
      }
      case 'boolean': {
        const t = node.boolText.trim();
        return t === 'true' || t === 'false' || this.isTemplateExpr(t);
      }
      case 'null': {
        const t = node.exprText.trim();
        return t === '' || t === 'null' || this.isTemplateExpr(t);
      }
      case 'array':
      case 'object': {
        if (isRoot && this.rootObjectOnly()) return true;
        if (node.children.length > 0) return true;
        const t = node.exprText.trim();
        return t === '' || this.isTemplateExpr(t);
      }
    }
  }

  private validateTree(node: JsonTreeNode): string | null {
    const isRoot = node === this.rootNode();
    if (isRoot && this.rootObjectOnly() && node.type !== 'object') {
      return 'Root value must be a JSON object ({ ... }).';
    }
    if (!this.isNodeValueValid(node, isRoot)) {
      const label = isRoot ? 'root' : node.key.trim() || 'item';
      switch (node.type) {
        case 'number':
          return `Property "${label}": enter a valid number or a {{...}} template variable.`;
        case 'boolean':
          return `Property "${label}": enter true, false, or a {{...}} template variable.`;
        case 'null':
          return `Property "${label}": enter null or a {{...}} template variable.`;
        default:
          return `Property "${label}": enter a valid {{...}} template variable or leave empty.`;
      }
    }

    if (node.type === 'object') {
      const seen = new Set<string>();
      for (const child of node.children) {
        const k = child.key.trim();
        if (!k) {
          return 'All object properties must have a non-empty key.';
        }
        if (seen.has(k)) {
          return `Duplicate property key "${k}" found.`;
        }
        seen.add(k);
        const childErr = this.validateTree(child);
        if (childErr) return childErr;
      }
    } else if (node.type === 'array') {
      for (const child of node.children) {
        const childErr = this.validateTree(child);
        if (childErr) return childErr;
      }
    }
    return null;
  }

  private isPlainObject(val: unknown): val is Record<string, unknown> {
    return typeof val === 'object' && val !== null && !Array.isArray(val);
  }

  private bumpTree(): void {
    this.treeVersion.update((v) => v + 1);
  }

  protected toggleExpand(node: JsonTreeNode): void {
    node.expanded = !node.expanded;
    this.bumpTree();
  }

  protected expandAll(): void {
    const walk = (n: JsonTreeNode): void => {
      if ((n.type === 'object' || n.type === 'array') && !this.isTemplateExpr(n.exprText)) {
        n.expanded = true;
        for (const c of n.children) walk(c);
      }
    };
    walk(this.rootNode());
    this.bumpTree();
  }

  protected collapseAll(): void {
    const root = this.rootNode();
    const walk = (n: JsonTreeNode, isRoot: boolean): void => {
      if (n.type === 'object' || n.type === 'array') {
        n.expanded = isRoot;
        for (const c of n.children) walk(c, false);
      }
    };
    walk(root, true);
    this.bumpTree();
  }

  protected onKeyChange(node: JsonTreeNode, newKey: string): void {
    node.key = newKey;
    this.errorMessage.set(null);
    this.bumpTree();
  }

  private getActiveTemplateExpr(node: JsonTreeNode): string {
    switch (node.type) {
      case 'string':
        return this.isTemplateExpr(node.strVal) ? node.strVal.trim() : '';
      case 'number':
        return this.isTemplateExpr(node.numText) ? node.numText.trim() : '';
      case 'boolean':
        return this.isTemplateExpr(node.boolText) ? node.boolText.trim() : '';
      case 'null':
      case 'array':
      case 'object':
        return this.isTemplateExpr(node.exprText) ? node.exprText.trim() : '';
    }
  }

  protected onTypeChange(node: JsonTreeNode, newType: JsonValueType): void {
    if (!newType || node.type === newType) return;
    if (node === this.rootNode() && this.rootObjectOnly() && newType !== 'object') {
      return;
    }

    const oldType = node.type;
    const tplExpr = this.getActiveTemplateExpr(node);

    if (newType === 'object' || newType === 'array') {
      if (oldType !== 'object' && oldType !== 'array') {
        node.children = [];
      }
      if (newType === 'object') {
        node.children.forEach((child, idx) => {
          if (!child.key.trim()) {
            child.key = `field${idx + 1}`;
          }
        });
      }
      if (tplExpr && node.children.length === 0) {
        node.exprText = tplExpr;
        node.expanded = false;
      } else {
        node.exprText = '';
        node.expanded = true;
      }
    } else {
      if (newType === 'string') {
        if (tplExpr) node.strVal = tplExpr;
        else if (oldType === 'number') node.strVal = node.numText;
        else if (oldType === 'boolean') node.strVal = node.boolText;
        else if (oldType === 'null') node.strVal = '';
      } else if (newType === 'number') {
        if (tplExpr) {
          node.numText = tplExpr;
        } else if (oldType === 'string') {
          const parsed = Number(node.strVal);
          node.numText = Number.isFinite(parsed) && node.strVal.trim() !== '' ? String(parsed) : '0';
        } else if (oldType === 'boolean') {
          node.numText = node.boolVal ? '1' : '0';
        } else {
          node.numText = '0';
        }
      } else if (newType === 'boolean') {
        if (tplExpr) {
          node.boolText = tplExpr;
        } else if (oldType === 'string') {
          const b = node.strVal.trim().toLowerCase() === 'true';
          node.boolVal = b;
          node.boolText = b ? 'true' : 'false';
        } else if (oldType === 'number') {
          const n = Number(node.numText);
          const b = Number.isFinite(n) && n !== 0;
          node.boolVal = b;
          node.boolText = b ? 'true' : 'false';
        } else {
          node.boolVal = false;
          node.boolText = 'false';
        }
      } else if (newType === 'null') {
        node.exprText = tplExpr;
      }
      node.children = [];
      node.expanded = false;
    }

    node.type = newType;
    this.errorMessage.set(null);
    this.bumpTree();
  }

  protected onStringChange(node: JsonTreeNode, val: string): void {
    node.strVal = val;
  }

  protected onNumberTextChange(node: JsonTreeNode, val: string): void {
    node.numText = val;
    this.errorMessage.set(null);
    this.bumpTree();
  }

  protected onBoolToggle(node: JsonTreeNode, checked: boolean): void {
    node.boolVal = !!checked;
    node.boolText = checked ? 'true' : 'false';
    this.errorMessage.set(null);
    this.bumpTree();
  }

  protected onBoolTextChange(node: JsonTreeNode, val: string): void {
    node.boolText = val;
    const t = val.trim();
    if (t === 'true') node.boolVal = true;
    else if (t === 'false') node.boolVal = false;
    this.errorMessage.set(null);
    this.bumpTree();
  }

  protected onContainerExprChange(node: JsonTreeNode, val: string): void {
    node.exprText = val;
    if (this.isTemplateExpr(val)) {
      node.expanded = false;
    }
    this.errorMessage.set(null);
    this.bumpTree();
  }

  protected addChild(container: JsonTreeNode): void {
    if (container.type !== 'object' && container.type !== 'array') return;
    container.exprText = '';
    container.expanded = true;

    let key = String(container.children.length);
    if (container.type === 'object') {
      const existing = new Set(container.children.map((c) => c.key.trim()));
      let n = container.children.length + 1;
      key = `field${n}`;
      while (existing.has(key)) {
        n += 1;
        key = `field${n}`;
      }
    }

    container.children.push(this.createNode(key, 'string'));
    this.errorMessage.set(null);
    this.bumpTree();
  }

  protected duplicateChild(parent: JsonTreeNode, index: number): void {
    const src = parent.children[index];
    if (!src) return;

    const cloneNode = (n: JsonTreeNode): JsonTreeNode => ({
      uid: this.nextUid(),
      key: n.key,
      type: n.type,
      strVal: n.strVal,
      numText: n.numText,
      boolVal: n.boolVal,
      boolText: n.boolText,
      exprText: n.exprText,
      expanded: n.expanded,
      children: n.children.map((c) => cloneNode(c)),
    });

    const copy = cloneNode(src);
    if (parent.type === 'object') {
      const existing = new Set(parent.children.map((c) => c.key.trim()));
      let candidate = `${src.key.trim() || 'field'}_copy`;
      let n = 2;
      while (existing.has(candidate)) {
        candidate = `${src.key.trim() || 'field'}_copy${n}`;
        n += 1;
      }
      copy.key = candidate;
    }

    parent.children.splice(index + 1, 0, copy);
    this.errorMessage.set(null);
    this.bumpTree();
  }

  protected moveChild(parent: JsonTreeNode, index: number, delta: -1 | 1): void {
    const target = index + delta;
    if (target < 0 || target >= parent.children.length) return;
    const items = parent.children;
    [items[index], items[target]] = [items[target], items[index]];
    this.bumpTree();
  }

  protected removeChild(parent: JsonTreeNode, index: number): void {
    parent.children.splice(index, 1);
    this.errorMessage.set(null);
    this.bumpTree();
  }

  protected resetEmptyObject(): void {
    this.rootNode.set(this.valueToTree({}, 'root'));
    this.rawText.set('{}');
    this.errorMessage.set(null);
    this.bumpTree();
  }

  protected onModeChange(nextMode: 'tree' | 'raw'): void {
    if (!nextMode || nextMode === this.mode()) return;

    if (nextMode === 'raw') {
      const err = this.validateTree(this.rootNode());
      if (err) {
        this.errorMessage.set(err);
        return;
      }
      this.rawText.set(this.serializeTree(this.rootNode()));
      this.errorMessage.set(null);
      this.mode.set('raw');
      return;
    }

    const trimmed = this.rawText().trim();
    try {
      const { parsed, tplSentinel } = trimmed
        ? this.parseInputJson(trimmed)
        : { parsed: {}, tplSentinel: '' };
      if (this.rootObjectOnly() && !this.isPlainObject(parsed)) {
        this.errorMessage.set('Root value must be a JSON object ({ ... }).');
        return;
      }
      this.rootNode.set(this.valueToTree(parsed, 'root', 0, tplSentinel));
      this.errorMessage.set(null);
      this.bumpTree();
      this.mode.set('tree');
    } catch (e) {
      this.errorMessage.set(
        `Invalid JSON: ${e instanceof Error ? e.message : String(e)}`,
      );
    }
  }

  protected onRawTextChange(val: string): void {
    this.rawText.set(val);
    const trimmed = val.trim();
    if (!trimmed) {
      this.errorMessage.set(null);
      return;
    }
    try {
      const { parsed } = this.parseInputJson(trimmed);
      if (this.rootObjectOnly() && !this.isPlainObject(parsed)) {
        this.errorMessage.set('Root value must be a JSON object ({ ... }).');
        return;
      }
      this.errorMessage.set(null);
    } catch (e) {
      this.errorMessage.set(
        `Invalid JSON: ${e instanceof Error ? e.message : String(e)}`,
      );
    }
  }

  protected formatRawJson(): void {
    const trimmed = this.rawText().trim();
    try {
      const { parsed, tplSentinel } = trimmed
        ? this.parseInputJson(trimmed)
        : { parsed: {}, tplSentinel: '' };
      if (this.rootObjectOnly() && !this.isPlainObject(parsed)) {
        this.errorMessage.set('Root value must be a JSON object ({ ... }).');
        return;
      }
      const tree = this.valueToTree(parsed, 'root', 0, tplSentinel);
      this.rawText.set(this.serializeTree(tree));
      this.errorMessage.set(null);
    } catch (e) {
      this.errorMessage.set(
        `Invalid JSON: ${e instanceof Error ? e.message : String(e)}`,
      );
    }
  }

  protected onDialogVisibleChange(vis: boolean): void {
    if (!vis) {
      this.visibleChange.emit(false);
    }
  }

  protected onCancel(): void {
    this.visibleChange.emit(false);
  }

  protected onApply(): void {
    if (this.mode() === 'tree') {
      const err = this.validateTree(this.rootNode());
      if (err) {
        this.errorMessage.set(err);
        return;
      }
      const formatted = this.serializeTree(this.rootNode());
      this.save.emit(formatted);
      this.visibleChange.emit(false);
      return;
    }

    const trimmed = this.rawText().trim();
    try {
      const { parsed, tplSentinel } = trimmed
        ? this.parseInputJson(trimmed)
        : { parsed: {}, tplSentinel: '' };
      if (this.rootObjectOnly() && !this.isPlainObject(parsed)) {
        this.errorMessage.set('Root value must be a JSON object ({ ... }).');
        return;
      }
      const tree = this.valueToTree(parsed, 'root', 0, tplSentinel);
      const formatted = this.serializeTree(tree);
      this.save.emit(formatted);
      this.visibleChange.emit(false);
    } catch (e) {
      this.errorMessage.set(
        `Invalid JSON: ${e instanceof Error ? e.message : String(e)}`,
      );
    }
  }
}
