import { Color } from "@helpers/requests"

export interface BoardTemplateResponse {
  id: string;
  creator: string;
  name: string;
  description: string;
  favourite: boolean;
  createdAt: Date;
  modifiedAt: Date;
};

export interface ColumnTemplateResponse {
  id: string;
  template: string;
  name: string;
  description: string;
  color: Color;
  visible: boolean;
  index: number;
};

export interface ColumnResponse {
  id: string;
  name: string;
  description: string;
  color: Color;
  visible: boolean;
  index: number;
}
