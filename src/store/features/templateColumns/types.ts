import {Color} from "constants/colors";

export type TemplateColumn = {
  id: string; // UUID
  template: string; // UUID
  name: string;
  description: string;
  color: Color;
  visible: boolean;
  index: number;
};

export type TemplateColumnAction = "create" | "edit" | "delete";

export type ExistenceStatus = {
  persisted: boolean;
  mode?: TemplateColumnAction;
};

export type EditableTemplateColumn = TemplateColumn & ExistenceStatus;

// `recommended` marks columns of recommended (instance) templates, so loading the custom templates keeps them and vice versa
export type StoredTemplateColumn = TemplateColumn & {recommended?: boolean};

export type TemplateColumnsState = StoredTemplateColumn[];
