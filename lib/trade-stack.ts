import * as cdk from 'aws-cdk-lib';
import { Construct } from 'constructs';
import * as lambda from 'aws-cdk-lib/aws-lambda';
import * as apigw from 'aws-cdk-lib/aws-apigateway';
import * as path from 'path';

export class TradeStack extends cdk.Stack {
  constructor(scope: Construct, id: string, props?: cdk.StackProps) {
    super(scope, id, props);

    // Simple Lambda function and API Gateway. Keep the stack minimal so it's
    // easy to understand and iterate on: build `lambda-asset/bootstrap`
    // (Linux static) before deploying.
    const assetPath = path.join(__dirname, '..', 'lambda-asset');
    const fn = new lambda.Function(this, 'TradeFunction', {
      runtime: lambda.Runtime.PROVIDED_AL2023,
      handler: 'bootstrap',
      code: lambda.Code.fromAsset(assetPath),
      timeout: cdk.Duration.seconds(15),
      environment: {},
    });

    // API Gateway REST API with /webhook POST
    const api = new apigw.LambdaRestApi(this, 'WebhookApi', {
      handler: fn,
      proxy: false,
      defaultCorsPreflightOptions: {
        allowOrigins: apigw.Cors.ALL_ORIGINS,
        allowMethods: apigw.Cors.ALL_METHODS,
      },
    });
    const webhook = api.root.addResource('webhook');
    webhook.addMethod('POST');

    new cdk.CfnOutput(this, 'WebhookUrl', { value: api.urlForPath('/webhook') });
  }
}
